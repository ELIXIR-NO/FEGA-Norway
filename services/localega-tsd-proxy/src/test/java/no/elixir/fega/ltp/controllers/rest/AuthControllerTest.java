package no.elixir.fega.ltp.controllers.rest;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.content;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.util.List;
import java.util.Map;
import no.elixir.fega.ltp.config.SecurityConfig;
import no.elixir.fega.ltp.errors.ErrorCode;
import no.elixir.fega.ltp.errors.ProblemAdvice;
import no.elixir.fega.ltp.errors.RequestIdFilter;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.webmvc.test.autoconfigure.WebMvcTest;
import org.springframework.context.annotation.Configuration;
import org.springframework.context.annotation.Import;
import org.springframework.http.HttpEntity;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.security.config.annotation.web.configuration.EnableWebSecurity;
import org.springframework.security.core.authority.SimpleGrantedAuthority;
import org.springframework.security.oauth2.client.OAuth2AuthorizedClient;
import org.springframework.security.oauth2.client.OAuth2AuthorizedClientService;
import org.springframework.security.oauth2.client.authentication.OAuth2AuthenticationToken;
import org.springframework.security.oauth2.client.registration.ClientRegistration;
import org.springframework.security.oauth2.client.registration.ClientRegistrationRepository;
import org.springframework.security.oauth2.core.AuthorizationGrantType;
import org.springframework.security.oauth2.core.OAuth2AccessToken;
import org.springframework.security.oauth2.core.OAuth2RefreshToken;
import org.springframework.security.oauth2.core.user.DefaultOAuth2User;
import org.springframework.test.context.TestPropertySource;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;
import org.springframework.util.MultiValueMap;
import org.springframework.web.client.HttpClientErrorException;
import org.springframework.web.client.ResourceAccessException;
import org.springframework.web.client.RestTemplate;

/** The refresh token endpoints: handing the token out after login and exchanging it at LS AAI. */
@WebMvcTest
@TestPropertySource(
    properties = {
      "spring.security.user.name=test-admin",
      "spring.security.user.password=test-admin-password",
    })
class AuthControllerTest {

  // Its own configuration rather than the application class, as in ErrorContractTest. Like in the
  // running proxy, no security chain covers /token/refresh.
  @Configuration
  @EnableWebSecurity
  @Import({AuthController.class, ProblemAdvice.class, RequestIdFilter.class, SecurityConfig.class})
  static class AuthSlice {}

  private static final String REGISTRATION_ID = "elixir-aai";
  private static final String TOKEN_URI = "https://login.example/oidc/token";
  private static final String USER = "user@lifescience-ri.eu";

  @Autowired private MockMvc mvc;

  @MockitoBean private OAuth2AuthorizedClientService authorizedClientService;
  @MockitoBean private ClientRegistrationRepository clientRegistrationRepository;
  @MockitoBean private RestTemplate restTemplate;

  @BeforeEach
  void knownClient() {
    when(clientRegistrationRepository.findByRegistrationId(REGISTRATION_ID))
        .thenReturn(registration());
  }

  @Test
  void refreshExchangesTheTokenAtLsAaiWithTheClientSecret() throws Exception {
    @SuppressWarnings("unchecked")
    ArgumentCaptor<HttpEntity<MultiValueMap<String, String>>> sent =
        ArgumentCaptor.forClass(HttpEntity.class);
    when(restTemplate.postForObject(eq(TOKEN_URI), sent.capture(), eq(Map.class)))
        .thenReturn(Map.of("access_token", "new-access", "refresh_token", "new-refresh"));

    mvc.perform(refresh("{\"refreshToken\":\"old-refresh\"}"))
        .andExpect(status().isOk())
        .andExpect(jsonPath("$.accessToken").value("new-access"))
        .andExpect(jsonPath("$.refreshToken").value("new-refresh"));

    HttpHeaders expected = new HttpHeaders();
    expected.setBasicAuth("test-client", "test-secret");
    assertThat(sent.getValue().getHeaders().getFirst(HttpHeaders.AUTHORIZATION))
        .isEqualTo(expected.getFirst(HttpHeaders.AUTHORIZATION));
    assertThat(sent.getValue().getBody())
        .containsEntry("grant_type", List.of("refresh_token"))
        .containsEntry("refresh_token", List.of("old-refresh"));
  }

  @Test
  void refreshKeepsTheRefreshTokenWhenLsAaiSendsNoNewOne() throws Exception {
    when(restTemplate.postForObject(eq(TOKEN_URI), any(), eq(Map.class)))
        .thenReturn(Map.of("access_token", "new-access"));

    mvc.perform(refresh("{\"refreshToken\":\"old-refresh\"}"))
        .andExpect(status().isOk())
        .andExpect(jsonPath("$.refreshToken").value("old-refresh"));
  }

  @Test
  void refreshTokenRefusedByLsAaiIsRefreshTokenInvalid() throws Exception {
    when(restTemplate.postForObject(eq(TOKEN_URI), any(), eq(Map.class)))
        .thenThrow(
            HttpClientErrorException.create(
                HttpStatus.BAD_REQUEST, "Bad Request", HttpHeaders.EMPTY, new byte[0], null));

    assertProblem(refresh("{\"refreshToken\":\"expired\"}"), ErrorCode.REFRESH_TOKEN_INVALID);
  }

  @Test
  void refreshTokenRefusedWithInvalidTokenIsRefreshTokenInvalid() throws Exception {
    when(restTemplate.postForObject(eq(TOKEN_URI), any(), eq(Map.class)))
        .thenThrow(unauthorized("{\"error\":\"invalid_token\"}"));

    assertProblem(refresh("{\"refreshToken\":\"expired\"}"), ErrorCode.REFRESH_TOKEN_INVALID);
  }

  // Not the user's fault, so no advice to log in again.
  @Test
  void clientCredentialsRefusedByLsAaiIsUpstreamFailed() throws Exception {
    when(restTemplate.postForObject(eq(TOKEN_URI), any(), eq(Map.class)))
        .thenThrow(unauthorized("{\"error\":\"invalid_client\"}"));

    assertProblem(refresh("{\"refreshToken\":\"old-refresh\"}"), ErrorCode.UPSTREAM_FAILED);
  }

  @Test
  void unreachableLsAaiIsUpstreamFailed() throws Exception {
    when(restTemplate.postForObject(eq(TOKEN_URI), any(), eq(Map.class)))
        .thenThrow(new ResourceAccessException("connection refused"));

    assertProblem(refresh("{\"refreshToken\":\"old-refresh\"}"), ErrorCode.UPSTREAM_FAILED);
  }

  @Test
  void refreshWithoutARefreshTokenIsInvalidRequest() throws Exception {
    assertProblem(refresh("{}"), ErrorCode.INVALID_REQUEST);
    verifyNoInteractions(restTemplate);
  }

  @Test
  void loggedInUserGetsTheRefreshToken() throws Exception {
    when(authorizedClientService.loadAuthorizedClient(REGISTRATION_ID, USER))
        .thenReturn(authorizedClient(new OAuth2RefreshToken("the-refresh-token", Instant.now())));

    mvc.perform(refreshTokenOfLoggedInUser())
        .andExpect(status().isOk())
        .andExpect(content().string("the-refresh-token"));
  }

  @Test
  void loginWithoutOfflineAccessHasNoRefreshToken() throws Exception {
    when(authorizedClientService.loadAuthorizedClient(REGISTRATION_ID, USER))
        .thenReturn(authorizedClient(null));

    mvc.perform(refreshTokenOfLoggedInUser()).andExpect(status().isNotFound());
  }

  private static HttpClientErrorException unauthorized(String body) {
    return HttpClientErrorException.create(
        HttpStatus.UNAUTHORIZED,
        "Unauthorized",
        HttpHeaders.EMPTY,
        body.getBytes(StandardCharsets.UTF_8),
        StandardCharsets.UTF_8);
  }

  private static MockHttpServletRequestBuilder refresh(String body) {
    return post("/token/refresh").contentType(MediaType.APPLICATION_JSON).content(body);
  }

  private static MockHttpServletRequestBuilder refreshTokenOfLoggedInUser() {
    List<SimpleGrantedAuthority> authorities = List.of(new SimpleGrantedAuthority("OIDC_USER"));
    OAuth2AuthenticationToken login =
        new OAuth2AuthenticationToken(
            new DefaultOAuth2User(authorities, Map.of("sub", USER), "sub"),
            authorities,
            REGISTRATION_ID);
    return get("/refresh-token").contentType(MediaType.APPLICATION_JSON).principal(login);
  }

  private void assertProblem(MockHttpServletRequestBuilder request, ErrorCode code)
      throws Exception {
    mvc.perform(request)
        .andExpect(status().is(code.getStatus().value()))
        .andExpect(content().contentTypeCompatibleWith(MediaType.APPLICATION_PROBLEM_JSON))
        .andExpect(jsonPath("$.code").value(code.name()))
        .andExpect(jsonPath("$.detail").value(code.getDetail()));
  }

  private static OAuth2AuthorizedClient authorizedClient(OAuth2RefreshToken refreshToken) {
    Instant now = Instant.now();
    OAuth2AccessToken accessToken =
        new OAuth2AccessToken(
            OAuth2AccessToken.TokenType.BEARER, "the-access-token", now, now.plusSeconds(60));
    return new OAuth2AuthorizedClient(registration(), USER, accessToken, refreshToken);
  }

  private static ClientRegistration registration() {
    return ClientRegistration.withRegistrationId(REGISTRATION_ID)
        .clientId("test-client")
        .clientSecret("test-secret")
        .authorizationGrantType(AuthorizationGrantType.AUTHORIZATION_CODE)
        .redirectUri("https://proxy.example/oidc-protected")
        .authorizationUri("https://login.example/oidc/authorize")
        .tokenUri(TOKEN_URI)
        .build();
  }
}
