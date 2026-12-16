package no.elixir.tsdapimock.endpoints.ega;

import jakarta.servlet.http.HttpServletRequest;
import java.math.BigDecimal;
import no.elixir.tsdapimock.core.exceptions.CredentialsMismatchException;
import no.elixir.tsdapimock.core.exceptions.FileProcessingException;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;

@RestController
@RequestMapping("/v1/{project}/ega/{userName}")
public class EgaFilesController {
  private final EgaFilesService egaFilesService;

  @Autowired
  public EgaFilesController(EgaFilesService egaFilesService) {
    this.egaFilesService = egaFilesService;
  }

  @GetMapping(value = "/resumables", produces = MediaType.APPLICATION_JSON_VALUE)
  public ResponseEntity<?> getResumableUploads(
      @PathVariable String project,
      @PathVariable String userName,
      @RequestHeader("Authorization") String authorization) {
    try {
      var response = egaFilesService.getResumableUploads(project, userName, authorization);
      return ResponseEntity.ok(response);
    } catch (CredentialsMismatchException e) {
      return ResponseEntity.status(HttpStatus.UNAUTHORIZED).body(e.getMessage());
    } catch (IllegalArgumentException e) {
      return ResponseEntity.status(HttpStatus.BAD_REQUEST).body(e.getMessage());
    }
  }

  @GetMapping(value = "/files", produces = MediaType.APPLICATION_JSON_VALUE)
  public ResponseEntity<?> getFiles(
      @PathVariable String project,
      @PathVariable String userName,
      @RequestHeader("Authorization") String authorizationHeader,
      @RequestParam(value = "page", required = false) String page,
      @RequestParam(value = "per_page", required = false) String perPage,
      HttpServletRequest request) {
    try {
      var response =
          egaFilesService.listInboxFiles(
              authorizationHeader, project, userName, page, perPage, request.getRequestURI());
      return ResponseEntity.status(HttpStatus.OK)
          .contentType(MediaType.APPLICATION_JSON)
          .body(response);
    } catch (CredentialsMismatchException e) {
      return ResponseEntity.status(HttpStatus.UNAUTHORIZED).body(e.getMessage());
    } catch (IllegalArgumentException e) {
      return ResponseEntity.status(HttpStatus.BAD_REQUEST).body(e.getMessage());
    }
  }

  /** Answers like TSD's HEAD on a file: its size and modification time, or 404. */
  @RequestMapping(value = "/files/{fileName}", method = RequestMethod.HEAD)
  public ResponseEntity<Void> getFileInfo(
      @PathVariable String project,
      @PathVariable String userName,
      @PathVariable String fileName,
      @RequestHeader("Authorization") String authorizationHeader) {
    try {
      return egaFilesService
          .findInboxFile(authorizationHeader, project, userName, fileName)
          .map(file ->
              ResponseEntity.ok()
                  .contentLength(file.length())
                  .contentType(MediaType.APPLICATION_OCTET_STREAM)
                  .header(
                      "Modified-Time", BigDecimal.valueOf(file.lastModified(), 3).toPlainString())
                  .<Void>build())
          .orElseGet(() -> ResponseEntity.notFound().build());
    } catch (CredentialsMismatchException e) {
      return ResponseEntity.status(HttpStatus.UNAUTHORIZED).build();
    } catch (IllegalArgumentException e) {
      return ResponseEntity.status(HttpStatus.BAD_REQUEST).build();
    }
  }

  @PatchMapping(
      value = "/files/{fileName}",
      consumes = MediaType.APPLICATION_OCTET_STREAM_VALUE,
      produces = MediaType.APPLICATION_JSON_VALUE)
  public ResponseEntity<?> handleResumableUpload(
      @PathVariable String project,
      @PathVariable String userName,
      @PathVariable String fileName,
      @RequestHeader("Authorization") String authorizationHeader,
      @RequestParam("chunk") String chunk,
      @RequestParam(value = "id", required = false) String id,
      @RequestBody(required = false) byte[] content) {
    try {
      var response =
          egaFilesService.handleResumableUpload(
              project, fileName, authorizationHeader, userName, chunk, id, content);
      return ResponseEntity.status(HttpStatus.CREATED).body(response);
    } catch (IllegalArgumentException e) {
      return ResponseEntity.status(HttpStatus.BAD_REQUEST).body(e.getMessage());
    } catch (CredentialsMismatchException e) {
      return ResponseEntity.status(HttpStatus.UNAUTHORIZED).body(e.getMessage());
    } catch (FileProcessingException e) {
      return ResponseEntity.status(HttpStatus.INTERNAL_SERVER_ERROR).body(e.getMessage());
    }
  }
}
