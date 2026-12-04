package no.uio.ifi.tc;

import java.io.Serial;
import java.util.NoSuchElementException;

/**
 * TSD lists no resumable upload with the requested ID: it was never started, is already finalized,
 * or TSD has discarded it.
 */
public class ResumableUploadNotFoundException extends NoSuchElementException {

  @Serial private static final long serialVersionUID = 1L;

  public ResumableUploadNotFoundException(String uploadId) {
    super("TSD lists no resumable upload " + uploadId);
  }
}
