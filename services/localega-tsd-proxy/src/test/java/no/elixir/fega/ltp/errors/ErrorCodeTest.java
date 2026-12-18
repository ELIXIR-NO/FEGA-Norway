package no.elixir.fega.ltp.errors;

import static org.assertj.core.api.Assertions.assertThat;

import java.util.Arrays;
import java.util.Map;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.EnumSource;

/**
 * Pins the released contract as literals. The other tests compare a response with the enum, so
 * without this an edit to the enum would change what clients receive and still pass.
 */
class ErrorCodeTest {

  private static final Map<String, Integer> STATUS =
      Map.ofEntries(
          Map.entry("MISSING_CREDENTIALS", 401),
          Map.entry("ELIXIR_AAI_TOKEN_INVALID", 401),
          Map.entry("REFRESH_TOKEN_INVALID", 401),
          Map.entry("EGA_AUTH_FAILED", 401),
          Map.entry("ADMIN_AUTH_FAILED", 401),
          Map.entry("VISA_DENIED", 403),
          Map.entry("ACCOUNT_MAPPING_CONFLICT", 403),
          Map.entry("FILE_NOT_FOUND", 404),
          Map.entry("FOLDER_NOT_FOUND", 404),
          Map.entry("UPLOAD_NOT_FOUND", 404),
          Map.entry("INVALID_REQUEST", 400),
          Map.entry("CHECKSUM_MISMATCH", 422),
          Map.entry("CEGA_UNAVAILABLE", 503),
          Map.entry("UPSTREAM_FAILED", 502),
          Map.entry("INTERNAL", 500));

  /** The details whose wording tells a client what to do next. */
  private static final Map<ErrorCode, String> DETAIL =
      Map.of(
          ErrorCode.FOLDER_NOT_FOUND,
          "The folder does not exist yet: no file has been placed in it.",
          ErrorCode.UPLOAD_NOT_FOUND,
          "The resumable upload does not exist: never started, already complete, or expired.");

  @ParameterizedTest
  @EnumSource(ErrorCode.class)
  void everyCodeKeepsItsNameAndStatus(ErrorCode code) {
    assertThat(STATUS).containsEntry(code.name(), code.getStatus().value());
  }

  @Test
  void noReleasedCodeIsRemovedOrRenamed() {
    assertThat(Arrays.stream(ErrorCode.values()).map(ErrorCode::name))
        .containsExactlyInAnyOrderElementsOf(STATUS.keySet());
  }

  @Test
  void theDetailsClientsActOnAreFixed() {
    DETAIL.forEach((code, detail) -> assertThat(code.getDetail()).isEqualTo(detail));
  }
}
