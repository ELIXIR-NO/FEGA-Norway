package no.uio.ifi.tc;

import static org.junit.jupiter.api.Assertions.*;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.Base64;
import no.uio.ifi.tc.model.pojo.TSDFile;
import no.uio.ifi.tc.model.pojo.TSDFiles;
import okhttp3.mockwebserver.MockResponse;
import okhttp3.mockwebserver.MockWebServer;
import okhttp3.mockwebserver.RecordedRequest;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

class TSDFileAPIClientFindFileTest {

  private static final String APP_ID = "ega";
  private static final String TSD_TOKEN =
      "header."
          + Base64.getUrlEncoder()
              .withoutPadding()
              .encodeToString("{\"user\":\"p11-user\"}".getBytes(StandardCharsets.UTF_8))
          + ".signature";

  private MockWebServer tsd;
  private TSDFileAPIClient client;

  @BeforeEach
  void setUp() throws IOException {
    tsd = new MockWebServer();
    tsd.start();
    client =
        new TSDFileAPIClient.Builder()
            .host(tsd.getHostName() + ":" + tsd.getPort())
            .accessKey("access-key")
            .build();
  }

  @AfterEach
  void tearDown() throws IOException {
    tsd.shutdown();
  }

  @Test
  void sendsAHeadToTheFilePathTheUploadUses() throws Exception {
    tsd.enqueue(new MockResponse().setResponseCode(404));

    client.findFile(TSD_TOKEN, APP_ID, "a.c4gh");

    RecordedRequest request = tsd.takeRequest();
    assertEquals("HEAD", request.getMethod());
    assertEquals("/v1/p11/ega/p11-user/files/a.c4gh", request.getPath());
    assertEquals("Bearer " + TSD_TOKEN, request.getHeader("Authorization"));
  }

  @Test
  void returnsTheFileWithItsSizeFromTheHeaders() throws IOException {
    tsd.enqueue(
        new MockResponse()
            .setResponseCode(200)
            .setHeader("Content-Length", "1234")
            .setHeader("Content-Type", "application/octet-stream")
            .setHeader("Modified-Time", "1764460800.0"));

    TSDFiles found = client.findFile(TSD_TOKEN, APP_ID, "a.c4gh");

    assertEquals(200, found.getStatusCode());
    assertEquals(1, found.getFiles().size());
    TSDFile file = found.getFiles().iterator().next();
    assertEquals("a.c4gh", file.getFileName());
    assertEquals(1234L, file.getSize());
    assertEquals("application/octet-stream", file.getMimeType());
  }

  @Test
  void returnsNoFilesAndTheStatusWhenTsdHasNoSuchFile() throws IOException {
    tsd.enqueue(new MockResponse().setResponseCode(404));

    TSDFiles found = client.findFile(TSD_TOKEN, APP_ID, "a.c4gh");

    assertEquals(404, found.getStatusCode());
    assertNotNull(found.getFiles());
    assertTrue(found.getFiles().isEmpty());
  }

  @Test
  void returnsNoFilesAndTheStatusWhenTsdRefusesTheHead() throws IOException {
    tsd.enqueue(new MockResponse().setResponseCode(405));

    TSDFiles found = client.findFile(TSD_TOKEN, APP_ID, "a.c4gh");

    assertEquals(405, found.getStatusCode());
    assertTrue(found.getFiles().isEmpty());
  }

  @Test
  void refusesANameThatWouldReachAnotherPath() {
    for (String name :
        new String[] {"..", ".", "../other/files/a.c4gh", "a\\b", "a?chunk=end", "a#b", "%2e%2e"}) {
      assertThrows(
          IllegalArgumentException.class, () -> client.findFile(TSD_TOKEN, APP_ID, name), name);
    }
    assertEquals(0, tsd.getRequestCount());
  }

  @Test
  void refusesANameThatTheHttpClientWouldRewriteIntoADotSegment() {
    for (String name :
        new String[] {
          ".. ", " ..", ". ", ".\t.", "\t..", "..\n", ".\r\n.", "a\tb", "a\r\nb", "a\u0000b"
        }) {
      assertThrows(
          IllegalArgumentException.class, () -> client.findFile(TSD_TOKEN, APP_ID, name), name);
    }
    assertEquals(0, tsd.getRequestCount());
  }

  @Test
  void looksUpANameWithASpaceInside() throws Exception {
    tsd.enqueue(new MockResponse().setResponseCode(404));

    client.findFile(TSD_TOKEN, APP_ID, "a b.c4gh");

    assertEquals("/v1/p11/ega/p11-user/files/a%20b.c4gh", tsd.takeRequest().getPath());
  }

  @Test
  void looksUpANameWithDotsInside() throws Exception {
    tsd.enqueue(new MockResponse().setResponseCode(404));

    client.findFile(TSD_TOKEN, APP_ID, "a..b.c4gh");

    assertEquals("/v1/p11/ega/p11-user/files/a..b.c4gh", tsd.takeRequest().getPath());
  }

  @Test
  void propagatesAConnectionFailure() throws IOException {
    tsd.shutdown();

    assertThrows(IOException.class, () -> client.findFile(TSD_TOKEN, APP_ID, "a.c4gh"));
  }
}
