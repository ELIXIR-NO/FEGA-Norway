package no.elixir.tsdapimock;

import static org.assertj.core.api.Assertions.assertThat;

import java.nio.file.Files;
import java.nio.file.Path;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.resttestclient.TestRestTemplate;
import org.springframework.boot.resttestclient.autoconfigure.AutoConfigureTestRestTemplate;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.http.*;
import org.springframework.test.context.ActiveProfiles;
import org.springframework.test.context.DynamicPropertyRegistry;
import org.springframework.test.context.DynamicPropertySource;

@ActiveProfiles("test")
@AutoConfigureTestRestTemplate
@SpringBootTest(webEnvironment = SpringBootTest.WebEnvironment.RANDOM_PORT)
class InboxFileLookupTest {

  private static final String PROJECT = "p-test";
  private static final String USER = "testUser";

  @TempDir static Path inboxRoot;

  @Autowired private TestRestTemplate restTemplate;

  @DynamicPropertySource
  static void importDirectory(DynamicPropertyRegistry registry) {
    registry.add("tsd.elixir.import", () -> inboxRoot + "/%s/%s/files/");
  }

  @BeforeAll
  static void fillInbox() throws Exception {
    Path inbox = Files.createDirectories(inboxRoot.resolve(PROJECT).resolve(USER).resolve("files"));
    Files.writeString(inbox.resolve("a.c4gh"), "twelve bytes");
    Files.createDirectories(inbox.resolve("folder"));
  }

  @Test
  void answersAnExistingFileWithItsSizeAndModificationTime() {
    ResponseEntity<Void> response = head(USER, "a.c4gh");

    assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
    assertThat(response.getHeaders().getContentLength()).isEqualTo(12);
    assertThat(response.getHeaders().getFirst("Modified-Time")).matches("\\d+\\.\\d+");
  }

  @Test
  void answers404ForAMissingFile() {
    assertThat(head(USER, "missing.c4gh").getStatusCode()).isEqualTo(HttpStatus.NOT_FOUND);
  }

  @Test
  void answers404ForAFolderNotCreatedYetAndLeavesItMissing() {
    assertThat(head("firstTimeUser", "a.c4gh").getStatusCode()).isEqualTo(HttpStatus.NOT_FOUND);
    assertThat(inboxRoot.resolve(PROJECT).resolve("firstTimeUser")).doesNotExist();
  }

  @Test
  void answers404ForADirectory() {
    assertThat(head(USER, "folder").getStatusCode()).isEqualTo(HttpStatus.NOT_FOUND);
  }

  private ResponseEntity<Void> head(String user, String fileName) {
    HttpHeaders headers = new HttpHeaders();
    headers.set("Authorization", "Bearer validToken");
    return restTemplate.exchange(
        "/v1/" + PROJECT + "/ega/" + user + "/files/" + fileName,
        HttpMethod.HEAD,
        new HttpEntity<>(headers),
        Void.class);
  }
}
