package no.elixir.fega.ltp.errors;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;
import static org.springframework.http.HttpHeaders.AUTHORIZATION;
import static org.springframework.http.HttpHeaders.CONTENT_DISPOSITION;
import static org.springframework.http.HttpHeaders.PROXY_AUTHORIZATION;
import static org.springframework.http.HttpHeaders.WWW_AUTHENTICATE;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.delete;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.patch;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;

import io.jsonwebtoken.Claims;
import io.jsonwebtoken.JwtException;
import io.jsonwebtoken.Jwts;
import io.jsonwebtoken.security.SignatureException;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.Base64;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.stream.Stream;
import no.elixir.clearinghouse.model.Visa;
import no.elixir.fega.ltp.aspects.AuthAspect;
import no.elixir.fega.ltp.aspects.CredentialsMappingAspect;
import no.elixir.fega.ltp.aspects.ProcessArgumentsAspect;
import no.elixir.fega.ltp.aspects.PublishMQAspect;
import no.elixir.fega.ltp.authentication.CEGACredentialsProvider;
import no.elixir.fega.ltp.config.SecurityConfig;
import no.elixir.fega.ltp.controllers.rest.ExportRequestController;
import no.elixir.fega.ltp.controllers.rest.ProxyController;
import no.elixir.fega.ltp.dto.Credentials;
import no.elixir.fega.ltp.exceptions.JsonSchemaValidationException;
import no.elixir.fega.ltp.services.ExportRequestService;
import no.elixir.fega.ltp.services.JsonSchemaValidationService;
import no.elixir.fega.ltp.services.TokenService;
import no.uio.ifi.tc.ResumableUploadNotFoundException;
import no.uio.ifi.tc.TSDFileAPIClient;
import no.uio.ifi.tc.model.pojo.Chunk;
import no.uio.ifi.tc.model.pojo.Message;
import no.uio.ifi.tc.model.pojo.ResumableUpload;
import no.uio.ifi.tc.model.pojo.ResumableUploads;
import no.uio.ifi.tc.model.pojo.TSDFile;
import no.uio.ifi.tc.model.pojo.TSDFileAPIResponse;
import no.uio.ifi.tc.model.pojo.TSDFiles;
import no.uio.ifi.tc.model.pojo.Token;
import org.apache.catalina.connector.ClientAbortException;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Named;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.Arguments;
import org.junit.jupiter.params.provider.CsvSource;
import org.junit.jupiter.params.provider.MethodSource;
import org.junit.jupiter.params.provider.ValueSource;
import org.mockito.stubbing.OngoingStubbing;
import org.springframework.amqp.AmqpConnectException;
import org.springframework.amqp.core.MessagePostProcessor;
import org.springframework.amqp.rabbit.core.RabbitTemplate;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.webmvc.test.autoconfigure.WebMvcTest;
import org.springframework.context.annotation.Configuration;
import org.springframework.context.annotation.EnableAspectJAutoProxy;
import org.springframework.context.annotation.Import;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.security.config.annotation.web.configuration.EnableWebSecurity;
import org.springframework.security.crypto.bcrypt.BCrypt;
import org.springframework.test.context.TestPropertySource;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.MvcResult;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;
import org.springframework.web.client.HttpClientErrorException;
import org.springframework.web.client.HttpServerErrorException;
import org.springframework.web.client.HttpStatusCodeException;
import org.springframework.web.client.ResourceAccessException;
import tools.jackson.databind.ObjectMapper;

/**
 * One test per {@link ErrorCode}: the status, the problem body and its members, driven through the
 * real aspects, controllers, advice and security chain. See ELIXIR-NO/FEGA-Norway#913.
 */
@WebMvcTest
@TestPropertySource(
    properties = {
      "spring.security.user.name=test-admin",
      "spring.security.user.password=test-admin-password",
      "elixir.client.id=test-client",
      "mq.tsd.exchange=sda",
      "mq.tsd.export-requests-routing-key=exportRequests",
      "mq.tsd.inbox-routing-key=inbox",
    })
class ErrorContractTest {

  // Its own configuration rather than the application class, whose test-client annotation and
  // OAuth2 login chain have no place in a MockMvc slice.
  @Configuration
  @EnableAspectJAutoProxy(proxyTargetClass = true)
  @EnableWebSecurity
  @Import({
    ProxyController.class,
    ExportRequestController.class,
    ProblemAdvice.class,
    RequestIdFilter.class,
    AuthAspect.class,
    ProcessArgumentsAspect.class,
    CredentialsMappingAspect.class,
    PublishMQAspect.class,
    SecurityConfig.class,
    ExportRequestService.class
  })
  static class ProxySlice {}

  private static final String LS_AAI_TOKEN = "header.payload.signature";
  private static final String TSD_TOKEN = "tsd-token";
  private static final String EGA_USER = "ega-user";
  private static final String EGA_PASSWORD = "ega-password";
  private static final String ELIXIR_ID = "user@lifescience-ri.eu";
  private static final String LEAK = "SENTINEL-LEAK-TEXT";
  private static final String SHA256 = "a".repeat(64);
  private static final String MD5 = "f".repeat(32);

  // Members a problem may carry; anything else would be leaked state.
  private static final List<String> PROBLEM_MEMBERS =
      List.of("type", "title", "status", "detail", "instance", "code", "requestId");

  @Autowired private MockMvc mvc;
  @Autowired private ObjectMapper objectMapper;

  @MockitoBean private TSDFileAPIClient tsd;
  @MockitoBean private CEGACredentialsProvider cega;
  @MockitoBean private TokenService tokenService;
  @MockitoBean private RabbitTemplate rabbitTemplate;
  @MockitoBean private JdbcTemplate jdbcTemplate;
  @MockitoBean private JsonSchemaValidationService jsonSchemaValidationService;

  @BeforeEach
  void validCredentialsAndTsd() throws Exception {
    Claims claims = Jwts.claims().subject(ELIXIR_ID).audience().add("test-client").and().build();
    when(tokenService.parseVerified(LS_AAI_TOKEN)).thenReturn(claims);
    when(tokenService.getControlledAccessGrantsVisas(LS_AAI_TOKEN)).thenReturn(List.of());

    Credentials credentials = new Credentials();
    credentials.setPasswordHash(BCrypt.hashpw(EGA_PASSWORD, BCrypt.gensalt(4)));
    when(cega.getCredentials(EGA_USER)).thenReturn(credentials);

    when(tsd.getToken(anyString(), anyString(), eq(LS_AAI_TOKEN))).thenReturn(token(200));
    when(jdbcTemplate.queryForList(anyString(), eq(String.class), any()))
        .thenReturn(List.of(ELIXIR_ID));
  }

  @Test
  void missingLsAaiTokenIsMissingCredentialsNotASpring400() throws Exception {
    assertProblem(get("/files").header(AUTHORIZATION, egaBasic()), ErrorCode.MISSING_CREDENTIALS);
    verifyNoInteractions(tsd);
  }

  @Test
  void missingEgaCredentialsIsMissingCredentials() throws Exception {
    assertProblem(
        get("/files").header(PROXY_AUTHORIZATION, bearer()), ErrorCode.MISSING_CREDENTIALS);
    verifyNoInteractions(tsd);
  }

  @Test
  void forgedLsAaiTokenIsTokenInvalidWithABearerChallenge() throws Exception {
    when(tokenService.parseVerified(LS_AAI_TOKEN)).thenThrow(tokenInvalid());

    MvcResult result = assertProblem(listInbox(), ErrorCode.ELIXIR_AAI_TOKEN_INVALID);

    assertThat(result.getResponse().getHeader(WWW_AUTHENTICATE))
        .isEqualTo("Bearer error=\"invalid_token\"");
    verifyNoInteractions(tsd);
  }

  @Test
  void tokenForAnotherAudienceIsTokenInvalid() throws Exception {
    Claims claims = Jwts.claims().subject(ELIXIR_ID).audience().add("other-client").and().build();
    when(tokenService.parseVerified(LS_AAI_TOKEN)).thenReturn(claims);

    assertProblem(listInbox(), ErrorCode.ELIXIR_AAI_TOKEN_INVALID);
    verifyNoInteractions(tsd);
  }

  @Test
  void tokenWithoutASubjectIsTokenInvalid() throws Exception {
    Claims claims = Jwts.claims().audience().add("test-client").and().build();
    when(tokenService.parseVerified(LS_AAI_TOKEN)).thenReturn(claims);

    assertProblem(listInbox(), ErrorCode.ELIXIR_AAI_TOKEN_INVALID);
    verifyNoInteractions(tsd);
  }

  @Test
  void unreachableVisaIssuerIsUpstreamFailed() throws Exception {
    when(tokenService.getControlledAccessGrantsVisas(LS_AAI_TOKEN))
        .thenThrow(
            new ProxyException(
                ErrorCode.UPSTREAM_FAILED,
                "userinfo unreachable",
                new IOException("Connection refused " + LEAK)));

    assertProblem(listInbox(), ErrorCode.UPSTREAM_FAILED);
    verifyNoInteractions(tsd);
  }

  @Test
  void wrongEgaPasswordIsEgaAuthFailedWithTheSameDetail() throws Exception {
    assertProblem(
        get("/files")
            .header(PROXY_AUTHORIZATION, bearer())
            .header(AUTHORIZATION, basic(EGA_USER, "wrong-password")),
        ErrorCode.EGA_AUTH_FAILED);
  }

  @ParameterizedTest
  @ValueSource(strings = {"Basic not-base64!", "Basic ZWdhLXVzZXI="})
  void malformedBasicCredentialsAreEgaAuthFailed(String authorization) throws Exception {
    assertProblem(
        get("/files").header(PROXY_AUTHORIZATION, bearer()).header(AUTHORIZATION, authorization),
        ErrorCode.EGA_AUTH_FAILED);
    verifyNoInteractions(cega);
  }

  /**
   * One dependency fails while the inbox is listed. Every failure carries the sentinel text, which
   * {@link #assertProblem} refuses to find in the answer.
   */
  static Stream<Arguments> failuresWhileListingTheInbox() {
    return Stream.of(
        failure(
            "an EGA user CEGA does not know",
            ErrorCode.EGA_AUTH_FAILED,
            t ->
                t.cegaFails(
                    cegaError(
                        HttpStatus.BAD_REQUEST, "Bad Request", "No info for that user " + LEAK))),
        failure(
            "CEGA's own error text",
            ErrorCode.EGA_AUTH_FAILED,
            t -> t.cegaFails(cegaError(HttpStatus.BAD_REQUEST, LEAK, LEAK))),
        // A 401 on the proxy's own CEGA login says nothing about the user's password.
        failure(
            "CEGA rejecting the proxy itself",
            ErrorCode.CEGA_UNAVAILABLE,
            t -> t.cegaFails(cegaError(HttpStatus.UNAUTHORIZED, "Unauthorized", LEAK))),
        failure(
            "a CEGA 5xx",
            ErrorCode.CEGA_UNAVAILABLE,
            t -> t.cegaFails(cegaError(HttpStatus.BAD_GATEWAY, LEAK, LEAK))),
        failure(
            "a CEGA outage",
            ErrorCode.CEGA_UNAVAILABLE,
            t -> t.cegaFails(new ResourceAccessException("I/O error: Connection refused " + LEAK))),
        failure(
            "unreachable token keys",
            ErrorCode.UPSTREAM_FAILED,
            t ->
                when(t.tokenService.parseVerified(LS_AAI_TOKEN))
                    .thenThrow(
                        new ProxyException(
                            ErrorCode.UPSTREAM_FAILED,
                            "JWKS unreachable",
                            new IOException("Unable to reach OpenID JWKS endpoint " + LEAK)))),
        failure(
            "a failed TSD token exchange (not a token error)",
            ErrorCode.UPSTREAM_FAILED,
            t ->
                when(t.tsd.getToken(anyString(), anyString(), eq(LS_AAI_TOKEN)))
                    .thenReturn(token(401))),
        failure(
            "a failed TSD listing (never an empty list)",
            ErrorCode.UPSTREAM_FAILED,
            t -> t.whenTsdListsFiles().thenReturn(listing(500, null))),
        failure(
            "a TSD error status with its own text",
            ErrorCode.UPSTREAM_FAILED,
            t -> {
              TSDFiles failed = listing(503, null);
              failed.setStatusText(LEAK);
              t.whenTsdListsFiles().thenReturn(failed);
            }),
        // TSD answers 404 for a user folder that does not exist yet: the inbox before the first
        // upload, the outbox before the first export. It answers a missing storage mount the same
        // way, so the code cannot tell the two apart until unioslo/tsd-file-api#450 is settled.
        failure(
            "a missing TSD folder",
            ErrorCode.FOLDER_NOT_FOUND,
            t -> t.whenTsdListsFiles().thenReturn(listing(404, null))),
        failure(
            "a TSD I/O failure",
            ErrorCode.UPSTREAM_FAILED,
            t -> t.whenTsdListsFiles().thenThrow(new IOException(LEAK))),
        // The TSD client refuses a TSD token that is not a JWT; that is TSD's fault, not the
        // user's.
        failure(
            "a malformed TSD token",
            ErrorCode.UPSTREAM_FAILED,
            t -> t.whenTsdListsFiles().thenThrow(new JwtException("Invalid JWT token " + LEAK))),
        failure(
            "an unexpected failure",
            ErrorCode.INTERNAL,
            t -> t.whenTsdListsFiles().thenThrow(new IllegalStateException("boom " + LEAK))));
  }

  @ParameterizedTest(name = "{0} is {1}")
  @MethodSource("failuresWhileListingTheInbox")
  void failureWhileListingTheInboxIsAnsweredWithItsCode(String name, ErrorCode code, Setup failure)
      throws Exception {
    failure.on(this);

    assertProblem(listInbox(), code);
  }

  @Test
  void emptyListingIsA200() throws Exception {
    whenTsdListsFiles().thenReturn(listing(200, List.of()));

    MvcResult result = mvc.perform(listInbox()).andReturn();

    assertThat(result.getResponse().getStatus()).isEqualTo(200);
    assertThat(body(result)).containsEntry("files", List.of());
  }

  @Test
  void outboxListingNeedsNoEgaCredentialsButInboxDoes() throws Exception {
    when(tsd.listFiles(eq(TSD_TOKEN), eq("egaout"), anyInt(), anyInt()))
        .thenReturn(listing(200, List.of()));

    MvcResult outbox =
        mvc.perform(get("/files").param("inbox", "false").header(PROXY_AUTHORIZATION, bearer()))
            .andReturn();
    assertThat(outbox.getResponse().getStatus()).isEqualTo(200);

    assertProblem(
        get("/files").param("inbox", "true").header(PROXY_AUTHORIZATION, bearer()),
        ErrorCode.MISSING_CREDENTIALS);
  }

  /** A file name must not route an inbox lookup to the outbox handler, which skips EGA auth. */
  @Test
  void aFileLookupNeedsEgaCredentialsOnTheInboxOnly() throws Exception {
    when(tsd.listFiles(eq(TSD_TOKEN), eq("egaout"), anyInt(), anyInt()))
        .thenReturn(listing(200, List.of()));

    MvcResult outbox =
        mvc.perform(
                get("/files")
                    .param("inbox", "false")
                    .param("fileName", "a.c4gh")
                    .header(PROXY_AUTHORIZATION, bearer()))
            .andReturn();
    assertThat(outbox.getResponse().getStatus()).isEqualTo(200);

    assertProblem(
        get("/files").param("fileName", "a.c4gh").header(PROXY_AUTHORIZATION, bearer()),
        ErrorCode.MISSING_CREDENTIALS);
    verify(tsd, never()).listFiles(anyString(), eq("ega"), anyInt(), anyInt());
    verify(tsd, never()).findFile(anyString(), anyString(), anyString());
  }

  /**
   * Only the exact "false" routes to the outbox, so the other old spellings must not list the
   * inbox.
   */
  @ParameterizedTest
  @ValueSource(strings = {"0", "FALSE", "TRUE", "no", "off", "1"})
  void anInboxValueOtherThanTrueOrFalseIsInvalidRequest(String inbox) throws Exception {
    assertProblem(listInbox().param("inbox", inbox), ErrorCode.INVALID_REQUEST);
    verify(tsd, never()).listFiles(anyString(), anyString(), anyInt(), anyInt());
  }

  @Test
  void clientAbortIsNotReportedAsAnUpstreamFailure() throws Exception {
    whenTsdListsFiles().thenThrow(new ClientAbortException("Broken pipe"));

    MvcResult result = mvc.perform(listInbox()).andReturn();

    assertThat(result.getResponse().getStatus()).isNotEqualTo(502);
    assertThat(result.getResponse().getContentAsString()).isEmpty();
  }

  @Test
  void downloadStreamsTheFileAsAnAttachment() throws Exception {
    whenTsdDownloads()
        .thenAnswer(invocation -> {
          invocation
              .getArgument(3, OutputStream.class)
              .write("crypt4gh".getBytes(StandardCharsets.UTF_8));
          return status(new TSDFileAPIResponse(), 200);
        });

    MvcResult result = mvc.perform(download()).andReturn();

    assertThat(result.getResponse().getStatus()).isEqualTo(200);
    assertThat(result.getResponse().getHeader(CONTENT_DISPOSITION)).contains("attachment");
    assertThat(result.getResponse().getContentAsString()).isEqualTo("crypt4gh");
  }

  @Test
  void downloadingAnEmptyFileIsStillAnAttachment() throws Exception {
    whenTsdDownloads().thenReturn(status(new TSDFileAPIResponse(), 200));

    MvcResult result = mvc.perform(download()).andReturn();

    assertThat(result.getResponse().getStatus()).isEqualTo(200);
    assertThat(result.getResponse().getContentType())
        .isEqualTo(MediaType.APPLICATION_OCTET_STREAM_VALUE);
    assertThat(result.getResponse().getHeader(CONTENT_DISPOSITION)).contains("attachment");
    assertThat(result.getResponse().getContentAsByteArray()).isEmpty();
  }

  @ParameterizedTest(name = "TSD answering {0} is {1}")
  @CsvSource({"404, FILE_NOT_FOUND", "403, UPSTREAM_FAILED"})
  void refusedDownloadIsAProblemNotAnAttachment(int tsdStatus, ErrorCode code) throws Exception {
    whenTsdDownloads().thenReturn(status(new TSDFileAPIResponse(), tsdStatus));

    assertNotAnAttachment(assertProblem(download(), code));
  }

  /**
   * Once the 200 and some bytes are out, the failure must reach the container so it drops the
   * connection; answering it as handled would end the chunked body cleanly on a truncated file.
   */
  @Test
  void downloadFailingAfterTheFirstBytesIsNotEndedAsAComplete200() throws Exception {
    whenTsdDownloads()
        .thenAnswer(invocation -> {
          OutputStream out = invocation.getArgument(3, OutputStream.class);
          out.write("first-segment".getBytes(StandardCharsets.UTF_8));
          out.flush();
          throw new IOException("TSD connection reset " + LEAK);
        });

    assertThatThrownBy(() -> mvc.perform(download()))
        .hasStackTraceContaining("TSD connection reset");
  }

  @ParameterizedTest(name = "TSD answering {0} is {1}")
  @CsvSource({"404, FILE_NOT_FOUND", "500, UPSTREAM_FAILED"})
  void refusedDeleteIsAProblemAndPublishesNothing(int tsdStatus, ErrorCode code) throws Exception {
    when(tsd.deleteFile(TSD_TOKEN, "ega", "a.c4gh")).thenReturn(status(new Message(), tsdStatus));

    assertProblem(deleteFile(), code);
    verifyNoInteractions(rabbitTemplate);
  }

  @Test
  void chunkWithoutMd5IsInvalidRequestBeforeTouchingTsd() throws Exception {
    assertProblem(
        withCredentials(patch("/stream/a.c4gh").content(new byte[] {1})),
        ErrorCode.INVALID_REQUEST);
    verify(tsd, never()).initializeResumableUpload(any(), any(), any(), any());
  }

  @Test
  void nonNumericChunkIsInvalidRequestBeforeSendingTheChunk() throws Exception {
    assertProblem(chunk("upload-1", "two"), ErrorCode.INVALID_REQUEST);
    verify(tsd, never()).uploadChunk(any(), any(), anyLong(), any(), any());
  }

  @Test
  void tsdRefusingTheFirstChunkIsUpstreamFailed() throws Exception {
    when(tsd.initializeResumableUpload(eq(TSD_TOKEN), eq("ega"), any(), eq("a.c4gh")))
        .thenReturn(status(new Chunk(), 507));

    assertProblem(firstChunk(), ErrorCode.UPSTREAM_FAILED);
  }

  @Test
  void checksumMismatchIsChecksumMismatchAndDiscardsTheUpload() throws Exception {
    tsdStoresTheFirstChunkWithAnotherMd5();

    assertProblem(firstChunk(), ErrorCode.CHECKSUM_MISMATCH);
    verify(tsd).deleteResumableUpload(TSD_TOKEN, "ega", "upload-1");
  }

  @Test
  void checksumMismatchStaysChecksumMismatchWhenTsdAlreadyDroppedTheUpload() throws Exception {
    tsdStoresTheFirstChunkWithAnotherMd5();
    when(tsd.deleteResumableUpload(TSD_TOKEN, "ega", "upload-1"))
        .thenThrow(new ResumableUploadNotFoundException("upload-1"));

    assertProblem(firstChunk(), ErrorCode.CHECKSUM_MISMATCH);
  }

  /** Chunk, finalize and resumable delete each name an upload; TSD may have discarded it. */
  static Stream<Arguments> callsNamingAnUpload() {
    return Stream.of(
        Arguments.of(Named.of("chunk", chunk("gone", "2"))),
        Arguments.of(
            Named.of(
                "finalize",
                withCredentials(
                    patch("/stream/a.c4gh").param("uploadId", "gone").param("chunk", "end")))),
        Arguments.of(
            Named.of("delete", withCredentials(delete("/resumables").param("uploadId", "gone")))));
  }

  @ParameterizedTest
  @MethodSource("callsNamingAnUpload")
  void unknownUploadIdIsUploadNotFound(MockHttpServletRequestBuilder call) throws Exception {
    ResumableUploadNotFoundException gone = new ResumableUploadNotFoundException("gone");
    when(tsd.uploadChunk(any(), any(), anyLong(), any(), any())).thenThrow(gone);
    when(tsd.finalizeResumableUpload(any(), any(), any())).thenThrow(gone);
    when(tsd.deleteResumableUpload(any(), any(), any())).thenThrow(gone);

    assertProblem(call, ErrorCode.UPLOAD_NOT_FOUND);
    verifyNoInteractions(rabbitTemplate);
  }

  @ParameterizedTest
  @MethodSource("callsNamingAnUpload")
  void tsdRefusingACallThatNamesAnUploadIsUpstreamFailed(MockHttpServletRequestBuilder call)
      throws Exception {
    when(tsd.uploadChunk(any(), any(), anyLong(), any(), any()))
        .thenReturn(status(new Chunk(), 500));
    when(tsd.finalizeResumableUpload(any(), any(), any())).thenReturn(status(new Chunk(), 500));
    when(tsd.deleteResumableUpload(any(), any(), any())).thenReturn(status(new Message(), 500));

    assertProblem(call, ErrorCode.UPSTREAM_FAILED);
    verifyNoInteractions(rabbitTemplate);
  }

  @Test
  void tsdRefusingTheResumablesListingIsUpstreamFailed() throws Exception {
    when(tsd.listResumableUploads(TSD_TOKEN, "ega"))
        .thenReturn(status(new ResumableUploads(), 500));

    assertProblem(withCredentials(get("/resumables")), ErrorCode.UPSTREAM_FAILED);
  }

  @Test
  void invalidNotifyIsInvalidRequest() throws Exception {
    assertProblem(notifyUpload("xyz"), ErrorCode.INVALID_REQUEST);
    verifyNoInteractions(rabbitTemplate);
  }

  @Test
  void egaAccountMappedToAnotherLsAaiAccountIsAccountMappingConflict() throws Exception {
    egaAccountIsMappedToSomeoneElse();

    assertProblem(notifyUpload(SHA256), ErrorCode.ACCOUNT_MAPPING_CONFLICT);
  }

  @Test
  void egaAccountMappedToAnotherLsAaiAccountIsAConflictOnUploadToo() throws Exception {
    when(tsd.finalizeResumableUpload(TSD_TOKEN, "ega", "upload-1"))
        .thenReturn(status(new Chunk(), 201));
    egaAccountIsMappedToSomeoneElse();

    assertProblem(
        withCredentials(
            patch("/stream/a.c4gh").param("uploadId", "upload-1").param("chunk", "end")),
        ErrorCode.ACCOUNT_MAPPING_CONFLICT);
  }

  /** The three calls that publish to the broker once TSD has done its part. */
  static Stream<Arguments> callsThatPublish() {
    return Stream.of(
        Arguments.of(
            Named.of(
                "finalize",
                withCredentials(
                    patch("/stream/a.c4gh")
                        .param("uploadId", "upload-1")
                        .param("chunk", "end")
                        .param("fileSize", "10")
                        .param("sha256", SHA256)))),
        Arguments.of(Named.of("notify", notifyUpload(SHA256))),
        Arguments.of(Named.of("delete", deleteFile())));
  }

  @ParameterizedTest
  @MethodSource("callsThatPublish")
  void brokerDownAfterTsdSucceededIsUpstreamFailed(MockHttpServletRequestBuilder call)
      throws Exception {
    when(tsd.finalizeResumableUpload(TSD_TOKEN, "ega", "upload-1"))
        .thenReturn(status(new Chunk(), 201));
    when(tsd.deleteFile(TSD_TOKEN, "ega", "a.c4gh")).thenReturn(status(new Message(), 200));
    brokerIsDown();

    assertProblem(call, ErrorCode.UPSTREAM_FAILED);
  }

  @Test
  void springsOwnClientErrorsKeepTheirStatusAndGetACodeAndATruthfulDetail() throws Exception {
    assertProblem(
        withCredentials(put("/files")),
        HttpStatus.METHOD_NOT_ALLOWED,
        "Method Not Allowed",
        "The endpoint does not support this HTTP method.",
        ErrorCode.INVALID_REQUEST);
    assertProblem(
        withCredentials(get("/no-such-endpoint")),
        HttpStatus.NOT_FOUND,
        "Not Found",
        "The proxy has no such endpoint.",
        ErrorCode.INVALID_REQUEST);
    assertProblem(
        withCredentials(delete("/files")),
        HttpStatus.BAD_REQUEST,
        "Bad Request",
        ErrorCode.INVALID_REQUEST.getDetail(),
        ErrorCode.INVALID_REQUEST);
  }

  @Test
  void exportWithoutAdminCredentialsIsMissingCredentialsWithoutABasicChallenge() throws Exception {
    MvcResult result = assertProblem(gdiExport(LS_AAI_TOKEN), ErrorCode.MISSING_CREDENTIALS);

    assertThat(result.getResponse().getHeader(WWW_AUTHENTICATE)).isNull();
  }

  @Test
  void exportWithWrongAdminCredentialsIsAdminAuthFailedWithoutABasicChallenge() throws Exception {
    MvcResult result =
        assertProblem(
            gdiExport(LS_AAI_TOKEN).header(AUTHORIZATION, basic("test-admin", "wrong-password")),
            ErrorCode.ADMIN_AUTH_FAILED);

    assertThat(result.getResponse().getHeader(WWW_AUTHENTICATE)).isNull();
  }

  @Test
  void exportWithANonBasicAuthorizationIsMissingCredentials() throws Exception {
    assertProblem(
        gdiExport(LS_AAI_TOKEN).header(AUTHORIZATION, bearer()), ErrorCode.MISSING_CREDENTIALS);
  }

  @Test
  void exportWithAForgedTokenIsTokenInvalidWithoutABearerChallenge() throws Exception {
    when(tokenService.parseVerified(LS_AAI_TOKEN)).thenThrow(tokenInvalid());

    MvcResult result =
        assertProblem(asAdmin(gdiExport(LS_AAI_TOKEN)), ErrorCode.ELIXIR_AAI_TOKEN_INVALID);

    assertThat(result.getResponse().getHeader(WWW_AUTHENTICATE)).isNull();
  }

  @Test
  void exportWithoutABodyIsInvalidRequest() throws Exception {
    assertProblem(
        asAdmin(post("/export/gdi").contentType(MediaType.APPLICATION_JSON)),
        HttpStatus.BAD_REQUEST,
        "Bad Request",
        ErrorCode.INVALID_REQUEST.getDetail(),
        ErrorCode.INVALID_REQUEST);
  }

  @Test
  void exportWithABlankTokenIsInvalidRequest() throws Exception {
    assertProblem(asAdmin(gdiExport(" ")), ErrorCode.INVALID_REQUEST);
    verifyNoInteractions(tokenService);
  }

  @Test
  void exportWithoutAMatchingVisaIsVisaDenied() throws Exception {
    assertProblem(asAdmin(gdiExport(LS_AAI_TOKEN)), ErrorCode.VISA_DENIED);
    verifyNoInteractions(rabbitTemplate);
  }

  @Test
  void gdiExportWithTheBrokerDownIsUpstreamFailed() throws Exception {
    Visa visa = mock(Visa.class);
    when(visa.getValue()).thenReturn("https://ega-archive.org/datasets/EGAD00000000001");
    when(visa.getRawToken()).thenReturn("visa-token");
    when(tokenService.getControlledAccessGrantsVisas(LS_AAI_TOKEN)).thenReturn(List.of(visa));
    brokerIsDown();

    assertProblem(asAdmin(gdiExport(LS_AAI_TOKEN)), ErrorCode.UPSTREAM_FAILED);
  }

  @Test
  void exportFailingTheMessageSchemaIsInvalidRequest() throws Exception {
    doThrow(new JsonSchemaValidationException("schema violation " + LEAK))
        .when(jsonSchemaValidationService)
        .validate(anyString());

    assertProblem(asAdmin(fegaExport()), ErrorCode.INVALID_REQUEST);
    verifyNoInteractions(rabbitTemplate);
  }

  @Test
  void exportWithTheBrokerDownIsUpstreamFailed() throws Exception {
    brokerIsDown();

    assertProblem(asAdmin(fegaExport()), ErrorCode.UPSTREAM_FAILED);
  }

  /**
   * Sends the request and asserts the status, the problem media type, the fixed detail, that {@code
   * code} and {@code requestId} are top-level members (where clients read them), and that the
   * sentinel text did not leak.
   */
  private MvcResult assertProblem(MockHttpServletRequestBuilder request, ErrorCode code)
      throws Exception {
    return assertProblem(request, code.getStatus(), code.getTitle(), code.getDetail(), code);
  }

  /** For Spring MVC's own refusals, which keep their status and title and get a generic code. */
  private MvcResult assertProblem(
      MockHttpServletRequestBuilder request,
      HttpStatus status,
      String title,
      String detail,
      ErrorCode code)
      throws Exception {
    MvcResult result = mvc.perform(request).andReturn();
    assertThat(result.getResponse().getStatus()).isEqualTo(status.value());
    assertThat(result.getResponse().getContentType())
        .startsWith(MediaType.APPLICATION_PROBLEM_JSON_VALUE);
    Map<String, Object> problem = body(result);
    assertThat(PROBLEM_MEMBERS).containsAll(problem.keySet());
    assertThat(problem)
        .containsEntry("status", status.value())
        .containsEntry("title", title)
        .containsEntry("detail", detail)
        .containsEntry("code", code.name());
    assertThat((String) problem.get("requestId")).isNotBlank();
    assertThat(result.getResponse().getContentAsString()).doesNotContain(LEAK);
    return result;
  }

  /**
   * A problem must not go out as a file to save. Spring's own {@code inline;filename=f.txt} may
   * stay: it guards a JSON body under a URL that ends in a file extension.
   */
  private static void assertNotAnAttachment(MvcResult result) {
    assertThat(result.getResponse().getHeaders(CONTENT_DISPOSITION))
        .noneMatch(value -> value.startsWith("attachment"));
  }

  @SuppressWarnings("unchecked")
  private Map<String, Object> body(MvcResult result) throws Exception {
    return objectMapper.readValue(result.getResponse().getContentAsString(), Map.class);
  }

  // Requests

  private static MockHttpServletRequestBuilder withCredentials(
      MockHttpServletRequestBuilder request) {
    return request.header(PROXY_AUTHORIZATION, bearer()).header(AUTHORIZATION, egaBasic());
  }

  private static MockHttpServletRequestBuilder asAdmin(MockHttpServletRequestBuilder request) {
    return request.header(AUTHORIZATION, basic("test-admin", "test-admin-password"));
  }

  private static MockHttpServletRequestBuilder listInbox() {
    return withCredentials(get("/files"));
  }

  private static MockHttpServletRequestBuilder download() {
    return get("/stream/a.c4gh").header(PROXY_AUTHORIZATION, bearer());
  }

  private static MockHttpServletRequestBuilder deleteFile() {
    return withCredentials(delete("/files").param("fileName", "a.c4gh"));
  }

  private static MockHttpServletRequestBuilder firstChunk() {
    return withCredentials(patch("/stream/a.c4gh").param("md5", MD5).content(new byte[] {1}));
  }

  private static MockHttpServletRequestBuilder chunk(String uploadId, String chunkNumber) {
    return firstChunk().param("uploadId", uploadId).param("chunk", chunkNumber);
  }

  private static MockHttpServletRequestBuilder notifyUpload(String sha256) {
    return withCredentials(
        post("/stream/a.c4gh/notify").param("fileSize", "10").param("sha256", sha256));
  }

  private static MockHttpServletRequestBuilder gdiExport(String accessToken) {
    return post("/export/gdi")
        .contentType(MediaType.APPLICATION_JSON)
        .content(
            """
            {"accessToken":"%s","id":"EGAD00000000001","userPublicKey":"key","type":"DATASET_ID"}\
            """
                .formatted(accessToken));
  }

  private static MockHttpServletRequestBuilder fegaExport() {
    return post("/export/fega")
        .contentType(MediaType.APPLICATION_JSON)
        .content(
            """
            {"visaToken":"visa","id":"EGAD00000000001","userPublicKey":"key","type":"DATASET_ID"}\
            """);
  }

  private static String bearer() {
    return "Bearer " + LS_AAI_TOKEN;
  }

  private static String egaBasic() {
    return basic(EGA_USER, EGA_PASSWORD);
  }

  private static String basic(String username, String password) {
    return "Basic "
        + Base64.getEncoder()
            .encodeToString((username + ":" + password).getBytes(StandardCharsets.UTF_8));
  }

  // Stubs

  /** Arranges one failure on the mocks of the running test, for a row of a parameterized test. */
  interface Setup {
    void on(ErrorContractTest test) throws Exception;
  }

  private static Arguments failure(String name, ErrorCode code, Setup setup) {
    return Arguments.of(name, code, setup);
  }

  private OngoingStubbing<TSDFiles> whenTsdListsFiles() throws IOException {
    return when(tsd.listFiles(eq(TSD_TOKEN), anyString(), anyInt(), anyInt()));
  }

  private OngoingStubbing<TSDFileAPIResponse> whenTsdDownloads() throws IOException {
    return when(
        tsd.downloadFile(eq(TSD_TOKEN), eq("egaout"), eq("a.c4gh"), any(OutputStream.class)));
  }

  /** TSD takes the first chunk as upload-1 but reports an md5 other than the one sent. */
  private void tsdStoresTheFirstChunkWithAnotherMd5() throws IOException {
    Chunk chunk = status(new Chunk(), 201);
    chunk.setId("upload-1");
    when(tsd.initializeResumableUpload(eq(TSD_TOKEN), eq("ega"), any(), eq("a.c4gh")))
        .thenReturn(chunk);
    ResumableUpload upload = new ResumableUpload();
    upload.setId("upload-1");
    upload.setMd5Sum("0".repeat(32));
    when(tsd.getResumableUpload(TSD_TOKEN, "ega", "upload-1")).thenReturn(Optional.of(upload));
  }

  private void cegaFails(Exception failure) throws Exception {
    when(cega.getCredentials(EGA_USER)).thenThrow(failure);
  }

  private static HttpStatusCodeException cegaError(
      HttpStatus status, String statusText, String body) {
    byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
    return status.is4xxClientError()
        ? HttpClientErrorException.create(
            status, statusText, HttpHeaders.EMPTY, bytes, StandardCharsets.UTF_8)
        : HttpServerErrorException.create(
            status, statusText, HttpHeaders.EMPTY, bytes, StandardCharsets.UTF_8);
  }

  private void egaAccountIsMappedToSomeoneElse() {
    when(jdbcTemplate.queryForList(anyString(), eq(String.class), any()))
        .thenReturn(List.of("someone-else@lifescience-ri.eu"));
  }

  private void brokerIsDown() {
    doThrow(new AmqpConnectException(new IOException("Connection refused " + LEAK)))
        .when(rabbitTemplate)
        .convertAndSend(
            anyString(), anyString(), any(Object.class), any(MessagePostProcessor.class));
  }

  private static ProxyException tokenInvalid() {
    return new ProxyException(
        ErrorCode.ELIXIR_AAI_TOKEN_INVALID,
        "verification failed",
        new SignatureException("JWT signature does not match " + LEAK));
  }

  private static Token token(int statusCode) {
    Token token = status(new Token(), statusCode);
    if (statusCode == 200) {
      token.setToken(TSD_TOKEN);
    }
    return token;
  }

  private static TSDFiles listing(int statusCode, List<TSDFile> files) {
    TSDFiles listing = status(new TSDFiles(), statusCode);
    listing.setFiles(files);
    return listing;
  }

  private static <T extends TSDFileAPIResponse> T status(T response, int statusCode) {
    response.setStatusCode(statusCode);
    return response;
  }
}
