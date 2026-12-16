package no.elixir.tsdapimock.endpoints.ega;

import java.io.File;
import java.io.IOException;
import java.math.BigInteger;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.BasicFileAttributes;
import java.time.ZoneId;
import java.time.format.DateTimeFormatter;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Optional;
import java.util.stream.Collectors;
import lombok.extern.slf4j.Slf4j;
import no.elixir.tsdapimock.core.exceptions.CredentialsMismatchException;
import no.elixir.tsdapimock.core.exceptions.FileProcessingException;
import no.elixir.tsdapimock.core.resumables.*;
import no.elixir.tsdapimock.core.utils.JwtService;
import no.elixir.tsdapimock.endpoints.egaout.dto.OutboxFileListingDto;
import no.elixir.tsdapimock.endpoints.egaout.dto.TSDFileDto;
import org.apache.commons.lang3.StringUtils;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.stereotype.Service;

@Slf4j
@Service
public class EgaFilesService {

  private static final int DEFAULT_PER_PAGE = 100;
  private static final int MAX_PER_PAGE = 50000;

  private final JwtService jwtService;
  private final Resumables resumables;

  private final ResumablesRepository resumablesRepository;

  @Autowired
  public EgaFilesService(
      JwtService jwtService, Resumables resumables, ResumablesRepository resumablesRepository) {
    this.jwtService = jwtService;
    this.resumables = resumables;
    this.resumablesRepository = resumablesRepository;
  }

  public ResumableUploadsResponseDto getResumableUploads(
      String project, String userName, String authorization) {
    if (!authorization.startsWith("Bearer ")) {
      throw new IllegalArgumentException("Header must contains a Bearer token");
    }
    if (!jwtService.verify(authorization)) {
      throw new CredentialsMismatchException("Invalid authorization token");
    }
    var resumableChunks = resumables.readResumableChunks();
    ArrayList<ResumableUploadDto> dtoList =
        resumableChunks.stream()
            .map(Resumables::convertToDto)
            .collect(Collectors.toCollection(ArrayList::new));

    return new ResumableUploadsResponseDto(dtoList);
  }

  public ResumableUploadDto handleResumableUpload(
      String project,
      String filename,
      String authorizationHeader,
      String userName,
      String chunk,
      String id,
      byte[] content)
      throws IllegalArgumentException, CredentialsMismatchException {

    if (!jwtService.verify(authorizationHeader)) {
      throw new CredentialsMismatchException("Invalid Authorization");
    }

    if (StringUtils.isEmpty(filename)) {
      throw new IllegalArgumentException("Filename cannot be empty");
    }

    ResumableUpload resumableUpload;
    if (StringUtils.isEmpty(id)) {
      resumableUpload = new ResumableUpload();
      resumableUpload.setFileName(filename);
      resumableUpload.setMaxChunk(new BigInteger(chunk));
      resumablesRepository.save(resumableUpload);
    } else {
      resumableUpload =
          resumablesRepository
              .findById(id)
              .orElseThrow(() -> new IllegalArgumentException("Invalid upload ID"));
    }
    ResumableUpload uploadedResumable;
    try {
      uploadedResumable =
          resumables.processChunk(userName, project, filename, chunk, content, resumableUpload);
    } catch (IOException e) {
      throw new FileProcessingException(e.getMessage());
    }

    return Resumables.convertToDto(uploadedResumable);
  }

  /**
   * Lists one page of the user's inbox, following the TSD file API: {@code page} is zero-based,
   * {@code per_page} is read only when {@code page} is given, and the returned {@code page} is the
   * link to the next page, or null on the last one.
   */
  public OutboxFileListingDto listInboxFiles(
      String authorizationHeader,
      String project,
      String userName,
      String page,
      String perPage,
      String baseUri) {
    if (!authorizationHeader.startsWith("Bearer ")) {
      throw new IllegalArgumentException("Header must contain a bearer auth token");
    }
    if (!jwtService.verify(authorizationHeader)) {
      throw new CredentialsMismatchException("Stream processing failed");
    }

    // As in the outbox, per_page only applies when page is present.
    long currentPage = 0;
    long pageSize = DEFAULT_PER_PAGE;
    if (page != null) {
      try {
        currentPage = Long.parseLong(page);
        if (perPage != null) {
          pageSize = Long.parseLong(perPage);
        }
      } catch (NumberFormatException e) {
        throw new IllegalArgumentException("next values must be integers");
      }
    }
    if (currentPage < 0) {
      throw new IllegalArgumentException("next values are natural numbers");
    }
    if (pageSize > MAX_PER_PAGE) {
      throw new IllegalArgumentException("per_page cannot exceed " + MAX_PER_PAGE);
    }

    boolean createUserDirectoryIfNotExists = false;
    // The directory order is unspecified, and a page must hold the same files on every request.
    List<File> files =
        resumables.listInboxFiles(project, userName, createUserDirectoryIfNotExists).stream()
            .filter(File::isFile)
            .sorted(Comparator.comparing(File::getName))
            .toList();

    // Clamp before multiplying to avoid overflow for very large page numbers.
    long offset =
        pageSize <= 0 || currentPage > files.size() ? files.size() : currentPage * pageSize;
    List<TSDFileDto> tsdFiles =
        files.stream()
            .skip(offset)
            .limit(Math.max(pageSize, 0))
            .map(file -> createTSDFileDtoFromFile(file, userName))
            .toList();

    boolean hasMore = offset + tsdFiles.size() < files.size();
    String nextPage = hasMore ? baseUri + "?page=" + (currentPage + 1) : null;
    return new OutboxFileListingDto(tsdFiles, nextPage);
  }

  public Optional<File> findInboxFile(
      String authorizationHeader, String project, String userName, String fileName) {
    if (!authorizationHeader.startsWith("Bearer ")) {
      throw new IllegalArgumentException("Header must contain a bearer auth token");
    }
    if (!jwtService.verify(authorizationHeader)) {
      throw new CredentialsMismatchException("Invalid authorization token");
    }
    return resumables.findInboxFile(project, userName, fileName);
  }

  /** Creates a TSDFileDto record from a File object. */
  private static TSDFileDto createTSDFileDtoFromFile(File file, String owner) {
    try {
      Path path = file.toPath();
      BasicFileAttributes attrs = Files.readAttributes(path, BasicFileAttributes.class);

      DateTimeFormatter formatter =
          DateTimeFormatter.ofPattern("yyyy-MM-dd HH:mm:ss").withZone(ZoneId.systemDefault());
      String modifiedDate = formatter.format(attrs.lastModifiedTime().toInstant());

      String mimeType = Files.probeContentType(path);
      if (mimeType == null) {
        mimeType = "application/octet-stream";
      }

      return new TSDFileDto(
          file.getName(),
          file.length(),
          modifiedDate,
          "/files/" + file.getName(),
          true,
          null,
          mimeType,
          owner);
    } catch (Exception e) {
      log.error("Error reading file attributes for: {}", file.getName(), e);
      return new TSDFileDto(
          file.getName(),
          file.length(),
          "Unknown",
          "/files/" + file.getName(),
          false,
          "Error reading file attributes",
          "application/octet-stream",
          owner);
    }
  }
}
