package no.elixir.fega.ltp.controllers.rest;

import jakarta.servlet.http.HttpServletResponse;
import java.io.IOException;
import java.io.InputStream;
import java.util.Optional;
import lombok.extern.slf4j.Slf4j;
import no.uio.ifi.tc.TSDFileAPIClient;
import no.uio.ifi.tc.model.pojo.Chunk;
import no.uio.ifi.tc.model.pojo.ResumableUpload;
import no.uio.ifi.tc.model.pojo.TSDFiles;
import no.uio.ifi.tc.model.pojo.Token;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.*;
import org.springframework.util.StringUtils;
import org.springframework.web.bind.annotation.*;

/** REST controller for proxying TSD File API requests. */
@Slf4j
@RestController
public class ProxyController {

  @Value("${tsd-auth.token-type}")
  private String tokenType;

  @Value("${tsd-auth.oidc-provider-name}")
  private String oidcType;

  @Value("${tsd.app-id}")
  private String tsdAppId;

  @Value("${tsd.app-out-id}")
  private String tsdAppOutId;

  @Value("${tsd.file-lookup-enabled}")
  private boolean fileLookupEnabled;

  @Autowired private TSDFileAPIClient tsdFileAPIClient;

  /**
   * Streams the file to the TSD File API.
   *
   * @param inputStream Binary file stream.
   * @param bearerAuthorization Elixir AAI token.
   * @param fileName File name.
   * @param uploadId Upload ID.
   * @param chunk Chunk number.
   * @param fileSize File size.
   * @param md5 MD5 digest.
   * @return Response code and test for the operation.
   * @throws IOException In case of I/O error.
   */
  @PatchMapping("/stream/{fileName}")
  public ResponseEntity<?> stream(
      InputStream inputStream,
      @RequestHeader(HttpHeaders.PROXY_AUTHORIZATION) String bearerAuthorization,
      @PathVariable("fileName") String fileName,
      @RequestParam(value = "uploadId", required = false) String uploadId,
      @RequestParam(value = "chunk", required = false) String chunk,
      @RequestParam(value = "fileSize", required = false) String fileSize,
      @RequestParam(value = "md5", required = false) String md5,
      @RequestParam(value = "sha256", required = false) String sha256)
      throws IOException {

    String elixirAAIIdToken = getElixirAAIToken(bearerAuthorization);
    Token token = tsdFileAPIClient.getToken(tokenType, oidcType, elixirAAIIdToken);

    byte[] chunkBytes = inputStream.readAllBytes();

    // new upload
    if (!StringUtils.hasLength(uploadId)) {
      Chunk response =
          tsdFileAPIClient.initializeResumableUpload(
              token.getToken(), tsdAppId, chunkBytes, fileName);
      return validateChunkChecksum(token, response, md5);
    }

    // finalizing upload
    if ("end".equalsIgnoreCase(chunk)) {
      return ResponseEntity.ok(
          tsdFileAPIClient.finalizeResumableUpload(token.getToken(), tsdAppId, uploadId));
    }

    // uploading an intermediate chunk
    Chunk response =
        tsdFileAPIClient.uploadChunk(
            token.getToken(), tsdAppId, Long.parseLong(chunk), chunkBytes, uploadId);
    return validateChunkChecksum(token, response, md5);
  }

  private ResponseEntity<?> validateChunkChecksum(Token token, Chunk response, String md5)
      throws IOException {
    if (md5 == null) {
      return ResponseEntity.badRequest().body("Missing MD5 checksum header.");
    }
    ResumableUpload resumableUpload =
        tsdFileAPIClient
            .getResumableUpload(token.getToken(), tsdAppId, response.getId())
            .orElseThrow();
    if (!md5.equalsIgnoreCase(resumableUpload.getMd5Sum())) {
      tsdFileAPIClient.deleteResumableUpload(token.getToken(), tsdAppId, response.getId());
      return ResponseEntity.status(HttpStatus.INTERNAL_SERVER_ERROR)
          .body(
              "Checksum mismatch. Resumable upload interrrupted and can't be resumed. Please, re-upload the whole file.");
    }
    return ResponseEntity.ok(response);
  }

  @GetMapping("/stream/{fileName}")
  public void stream(
      HttpServletResponse response,
      @RequestHeader(HttpHeaders.PROXY_AUTHORIZATION) String bearerAuthorization,
      @PathVariable("fileName") String fileName)
      throws IOException {
    Token token =
        tsdFileAPIClient.getToken(tokenType, oidcType, getElixirAAIToken(bearerAuthorization));
    response.addHeader(HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_OCTET_STREAM.toString());
    response.addHeader(
        HttpHeaders.CONTENT_DISPOSITION,
        ContentDisposition.builder("attachment").filename(fileName).build().toString());
    tsdFileAPIClient.downloadFile(
        token.getToken(), tsdAppOutId, fileName, response.getOutputStream());
  }

  /**
   * Lists uploaded or exported files. With a file name, and with <code>tsd.file-lookup-enabled
   * </code> on, answers for that one file: the list holds the file or nothing. When the lookup is
   * off or TSD cannot answer for one file, the answer is the plain listing page, which a client
   * searches as it would without the file name.
   *
   * @param bearerAuthorization Elixir AAI token.
   * @param inbox <code>true</code> for listing inbox, <code>false</code> for listing outbox.
   * @param fileName Name of the one file to look up.
   * @return List of uploaded files.
   */
  @GetMapping("/files")
  public ResponseEntity<?> getFiles(
      @RequestHeader(HttpHeaders.PROXY_AUTHORIZATION) String bearerAuthorization,
      @RequestParam(value = "inbox", defaultValue = "true") boolean inbox,
      @RequestParam(value = "page", defaultValue = "0") int page,
      @RequestParam(value = "per_page", defaultValue = "50000") int perPage,
      @RequestParam(value = "fileName", required = false) String fileName)
      throws IOException {

    Token token =
        tsdFileAPIClient.getToken(tokenType, oidcType, getElixirAAIToken(bearerAuthorization));
    String appId = inbox ? tsdAppId : tsdAppOutId;

    if (fileLookupEnabled && StringUtils.hasLength(fileName)) {
      Optional<TSDFiles> found = findFile(token.getToken(), appId, fileName);
      if (found.isPresent()) {
        return ResponseEntity.ok(found.get());
      }
    }

    TSDFiles tsdFiles = tsdFileAPIClient.listFiles(token.getToken(), appId, page, perPage);

    log.info(
        "Files returned: {}, page: {}, perPage: {}", tsdFiles.getFiles().size(), page, perPage);

    return ResponseEntity.ok(tsdFiles);
  }

  /**
   * Asks TSD about one file, which spares it a listing that times out on a large inbox. TSD answers
   * 404 for a missing folder as for a missing file; both mean the file is not there. Anything else
   * (a name that is not a single path segment, HEAD not allowed on the backend, a reserved name, a
   * failure) gives an empty optional, so the caller falls back to the listing.
   */
  private Optional<TSDFiles> findFile(String token, String appId, String fileName) {
    try {
      TSDFiles found = tsdFileAPIClient.findFile(token, appId, fileName);
      HttpStatusCode status = HttpStatusCode.valueOf(found.getStatusCode());
      if (status.is2xxSuccessful() || status.isSameCodeAs(HttpStatus.NOT_FOUND)) {
        return Optional.of(found);
      }
      log.warn("TSD lookup answered {}, falling back to the listing", found.getStatusCode());
    } catch (IOException | IllegalArgumentException e) {
      log.warn("TSD lookup failed, falling back to the listing", e);
    }
    return Optional.empty();
  }

  /**
   * Deletes uploaded file.
   *
   * @param bearerAuthorization Elixir AAI token.
   * @param fileName File name.
   * @return Response code and text for the operation.
   */
  @DeleteMapping("/files")
  public ResponseEntity<?> deleteFile(
      @RequestHeader(HttpHeaders.PROXY_AUTHORIZATION) String bearerAuthorization,
      @RequestParam(value = "fileName") String fileName)
      throws IOException {
    Token token =
        tsdFileAPIClient.getToken(tokenType, oidcType, getElixirAAIToken(bearerAuthorization));
    var deleteResponse = tsdFileAPIClient.deleteFile(token.getToken(), tsdAppId, fileName);
    return ResponseEntity.status(deleteResponse.getStatusCode()).body(deleteResponse);
  }

  /**
   * Lists resumable uploads.
   *
   * @param bearerAuthorization Elixir AAI token.
   * @param uploadId Upload ID.
   * @return List of resumable uploads.
   */
  @GetMapping("/resumables")
  public ResponseEntity<?> getResumables(
      @RequestHeader(HttpHeaders.PROXY_AUTHORIZATION) String bearerAuthorization,
      @RequestParam(value = "uploadId", required = false) String uploadId)
      throws IOException {
    Token token =
        tsdFileAPIClient.getToken(tokenType, oidcType, getElixirAAIToken(bearerAuthorization));
    if (!StringUtils.hasLength(uploadId)) {
      return ResponseEntity.ok(tsdFileAPIClient.listResumableUploads(token.getToken(), tsdAppId));
    } else {
      return ResponseEntity.ok(
          tsdFileAPIClient.getResumableUpload(token.getToken(), tsdAppId, uploadId));
    }
  }

  /**
   * Deletes resumable upload.
   *
   * @param bearerAuthorization Elixir AAI token.
   * @param uploadId Upload ID.
   * @return Response code and text for the operation.
   */
  @DeleteMapping("/resumables")
  public ResponseEntity<?> deleteResumable(
      @RequestHeader(HttpHeaders.PROXY_AUTHORIZATION) String bearerAuthorization,
      @RequestParam(value = "uploadId") String uploadId)
      throws IOException {
    Token token =
        tsdFileAPIClient.getToken(tokenType, oidcType, getElixirAAIToken(bearerAuthorization));
    return ResponseEntity.ok(
        tsdFileAPIClient.deleteResumableUpload(token.getToken(), tsdAppId, uploadId));
  }

  /**
   * Notifies the proxy that a direct upload (-b mode) has completed. Triggers the RabbitMQ inbox
   * message publication for the SDA pipeline.
   *
   * @param request HTTP servlet request (for setting attributes consumed by aspects).
   * @param fileName Uploaded file name.
   * @param fileSize Total file size in bytes.
   * @param sha256 SHA-256 checksum of the entire file.
   * @return 200 OK on success, 400 on invalid input.
   */
  @PostMapping("/stream/{fileName}/notify")
  public ResponseEntity<?> notifyUploadComplete(
      jakarta.servlet.http.HttpServletRequest request,
      @PathVariable("fileName") String fileName,
      @RequestParam("fileSize") String fileSize,
      @RequestParam("sha256") String sha256) {

    if (fileName.contains("..") || fileName.contains("/") || fileName.contains("\\")) {
      return ResponseEntity.badRequest().body("Invalid file name.");
    }
    long parsedFileSize;
    try {
      parsedFileSize = Long.parseLong(fileSize);
    } catch (NumberFormatException e) {
      return ResponseEntity.badRequest().body("fileSize must be a valid number.");
    }
    if (parsedFileSize <= 0) {
      return ResponseEntity.badRequest().body("fileSize must be positive.");
    }
    if (sha256 == null || !sha256.matches("^[a-fA-F0-9]{64}$")) {
      return ResponseEntity.badRequest().body("sha256 must be a 64-character hex string.");
    }

    request.setAttribute(no.elixir.fega.ltp.aspects.ProcessArgumentsAspect.FILE_NAME, fileName);
    request.setAttribute(no.elixir.fega.ltp.aspects.ProcessArgumentsAspect.FILE_SIZE, fileSize);
    request.setAttribute(no.elixir.fega.ltp.aspects.ProcessArgumentsAspect.SHA256, sha256);
    request.setAttribute(no.elixir.fega.ltp.aspects.ProcessArgumentsAspect.CHUNK, "end");

    return ResponseEntity.ok().build();
  }

  protected String getElixirAAIToken(String bearerAuthorization) {
    return bearerAuthorization.replace("Bearer ", "");
  }
}
