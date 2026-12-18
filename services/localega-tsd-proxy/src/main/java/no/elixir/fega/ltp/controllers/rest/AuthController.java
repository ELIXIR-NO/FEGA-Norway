package no.elixir.fega.ltp.controllers.rest;

import java.util.Map;
import lombok.extern.slf4j.Slf4j;
import no.elixir.fega.ltp.errors.ErrorCode;
import no.elixir.fega.ltp.errors.ProxyException;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.http.HttpEntity;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.security.core.annotation.AuthenticationPrincipal;
import org.springframework.security.oauth2.client.OAuth2AuthorizedClient;
import org.springframework.security.oauth2.client.OAuth2AuthorizedClientService;
import org.springframework.security.oauth2.client.authentication.OAuth2AuthenticationToken;
import org.springframework.security.oauth2.client.registration.ClientRegistration;
import org.springframework.security.oauth2.client.registration.ClientRegistrationRepository;
import org.springframework.security.oauth2.core.OAuth2RefreshToken;
import org.springframework.security.oauth2.core.oidc.user.OidcUser;
import org.springframework.util.LinkedMultiValueMap;
import org.springframework.util.MultiValueMap;
import org.springframework.util.StringUtils;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.client.HttpClientErrorException;
import org.springframework.web.client.RestClientException;
import org.springframework.web.client.RestTemplate;

/** REST controller that handles OIDC authentication. */
@Slf4j
@RestController
public class AuthController {

  private static final String REGISTRATION_ID = "elixir-aai";

  private final OAuth2AuthorizedClientService authorizedClientService;
  private final ClientRegistrationRepository clientRegistrationRepository;
  private final RestTemplate restTemplate;

  @Autowired
  public AuthController(
      OAuth2AuthorizedClientService authorizedClientService,
      ClientRegistrationRepository clientRegistrationRepository,
      RestTemplate restTemplate) {
    this.authorizedClientService = authorizedClientService;
    this.clientRegistrationRepository = clientRegistrationRepository;
    this.restTemplate = restTemplate;
  }

  /**
   * Returns access token.
   *
   * @param authentication <code>OAuth2AuthenticationToken</code>.
   * @return Access token.
   */
  @GetMapping(
      value = "/token",
      consumes = MediaType.APPLICATION_JSON_VALUE,
      produces = MediaType.TEXT_PLAIN_VALUE)
  public ResponseEntity<String> index(OAuth2AuthenticationToken authentication) {
    OAuth2AuthorizedClient oAuth2AuthorizedClient =
        authorizedClientService.loadAuthorizedClient(
            authentication.getAuthorizedClientRegistrationId(), authentication.getName());
    log.info("User authenticated: {}", authentication.getPrincipal().getName());
    return ResponseEntity.ok(oAuth2AuthorizedClient.getAccessToken().getTokenValue());
  }

  /**
   * Returns the refresh token of the logged-in user. There is one only if the login requested the
   * <code>offline_access</code> scope.
   *
   * @param authentication <code>OAuth2AuthenticationToken</code>.
   * @return Refresh token, or 404 if the login did not yield one.
   */
  @GetMapping(
      value = "/refresh-token",
      consumes = MediaType.APPLICATION_JSON_VALUE,
      produces = MediaType.TEXT_PLAIN_VALUE)
  public ResponseEntity<String> refreshToken(OAuth2AuthenticationToken authentication) {
    OAuth2AuthorizedClient oAuth2AuthorizedClient =
        authorizedClientService.loadAuthorizedClient(
            authentication.getAuthorizedClientRegistrationId(), authentication.getName());
    OAuth2RefreshToken refreshToken = oAuth2AuthorizedClient.getRefreshToken();
    if (refreshToken == null) {
      return ResponseEntity.notFound().build();
    }
    return ResponseEntity.ok(refreshToken.getTokenValue());
  }

  /**
   * Exchanges a refresh token for a new access token at LS AAI. Only this service can do that for
   * its users, because the exchange needs the client secret.
   *
   * @param request The refresh token to use.
   * @return The new access token, and the refresh token to use next time: LS AAI may replace it.
   */
  @PostMapping(
      value = "/token/refresh",
      consumes = MediaType.APPLICATION_JSON_VALUE,
      produces = MediaType.APPLICATION_JSON_VALUE)
  public RefreshedTokens refresh(@RequestBody RefreshRequest request) {
    if (!StringUtils.hasText(request.refreshToken())) {
      throw new ProxyException(ErrorCode.INVALID_REQUEST, "Refresh without a refresh token");
    }
    ClientRegistration registration =
        clientRegistrationRepository.findByRegistrationId(REGISTRATION_ID);
    HttpHeaders headers = new HttpHeaders();
    headers.setBasicAuth(registration.getClientId(), registration.getClientSecret());
    headers.setContentType(MediaType.APPLICATION_FORM_URLENCODED);
    MultiValueMap<String, String> form = new LinkedMultiValueMap<>();
    form.add("grant_type", "refresh_token");
    form.add("refresh_token", request.refreshToken());

    Map<?, ?> tokens;
    try {
      tokens =
          restTemplate.postForObject(
              registration.getProviderDetails().getTokenUri(),
              new HttpEntity<>(form, headers),
              Map.class);
    } catch (HttpClientErrorException e) {
      if (refreshTokenRefused(e)) {
        throw new ProxyException(
            ErrorCode.REFRESH_TOKEN_INVALID, "LS AAI refused the refresh token", e);
      }
      throw new ProxyException(ErrorCode.UPSTREAM_FAILED, "LS AAI token refresh failed", e);
    } catch (RestClientException e) {
      throw new ProxyException(ErrorCode.UPSTREAM_FAILED, "LS AAI token refresh failed", e);
    }
    if (tokens == null || !(tokens.get("access_token") instanceof String accessToken)) {
      throw new ProxyException(
          ErrorCode.UPSTREAM_FAILED, "LS AAI token refresh returned no access token");
    }
    String nextRefreshToken =
        tokens.get("refresh_token") instanceof String rotated ? rotated : request.refreshToken();
    return new RefreshedTokens(accessToken, nextRefreshToken);
  }

  /**
   * RFC 6749 answers a refresh token that is not accepted with 400 invalid_grant. Servers built on
   * Spring Security OAuth, which LS AAI looks to be, answer 401 invalid_token instead. Any other
   * 401 is about our own client credentials.
   */
  private static boolean refreshTokenRefused(HttpClientErrorException e) {
    if (e.getStatusCode().isSameCodeAs(HttpStatus.BAD_REQUEST)) {
      return true;
    }
    return e.getStatusCode().isSameCodeAs(HttpStatus.UNAUTHORIZED)
        && e.getResponseBodyAsString().contains("invalid_token");
  }

  /**
   * Returns OIDC principal.
   *
   * @param principal <code>OidcUser</code>.
   * @return OIDC principal.
   */
  @GetMapping(
      value = "/user",
      consumes = MediaType.APPLICATION_JSON_VALUE,
      produces = MediaType.APPLICATION_JSON_VALUE)
  public ResponseEntity<OidcUser> token(@AuthenticationPrincipal OidcUser principal) {
    log.info("User authenticated: {}", principal.getName());
    return ResponseEntity.ok(principal);
  }

  /** Body of a refresh request. */
  public record RefreshRequest(String refreshToken) {}

  /** Answer to a refresh request. */
  public record RefreshedTokens(String accessToken, String refreshToken) {}
}
