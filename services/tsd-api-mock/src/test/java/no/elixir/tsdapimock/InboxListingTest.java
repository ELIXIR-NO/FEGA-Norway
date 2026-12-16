package no.elixir.tsdapimock;

import static org.assertj.core.api.Assertions.assertThat;

import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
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
import tools.jackson.databind.JsonNode;
import tools.jackson.databind.ObjectMapper;

@ActiveProfiles("test")
@AutoConfigureTestRestTemplate
@SpringBootTest(webEnvironment = SpringBootTest.WebEnvironment.RANDOM_PORT)
class InboxListingTest {

  private static final String URL = "/v1/p-test/ega/testUser/files";
  private static final String EMPTY_INBOX_URL = "/v1/p-test/ega/emptyUser/files";

  @TempDir static Path inboxRoot;

  @Autowired private TestRestTemplate restTemplate;

  @DynamicPropertySource
  static void importDirectory(DynamicPropertyRegistry registry) {
    registry.add("tsd.elixir.import", () -> inboxRoot + "/%s/%s/files/");
  }

  @BeforeAll
  static void fillInbox() throws Exception {
    Path inbox = Files.createDirectories(inboxRoot.resolve("p-test/testUser/files"));
    for (String name : List.of("c.c4gh", "a.c4gh", "b.c4gh", "d.c4gh")) {
      Files.writeString(inbox.resolve(name), name);
    }
    Files.createDirectory(inbox.resolve("a-folder"));
    Files.createDirectories(inboxRoot.resolve("p-test/emptyUser/files"));
  }

  @Test
  void stopsAfterAFullLastPage() throws Exception {
    JsonNode first = listing(URL + "?page=0&per_page=2");
    assertThat(fileNames(first)).containsExactly("a.c4gh", "b.c4gh");
    String nextPage = first.get("page").asString();
    assertThat(nextPage).isEqualTo(URL + "?page=1");

    JsonNode last = listing(nextPage + "&per_page=2");
    assertThat(fileNames(last)).containsExactly("c.c4gh", "d.c4gh");
    assertThat(last.get("page").isNull()).isTrue();
  }

  @Test
  void returnsAPartialLastPage() throws Exception {
    JsonNode last = listing(URL + "?page=1&per_page=3");
    assertThat(fileNames(last)).containsExactly("d.c4gh");
    assertThat(last.get("page").isNull()).isTrue();
  }

  @Test
  void listsEveryFileWithoutPage() throws Exception {
    for (String query : List.of("", "?per_page=2")) {
      JsonNode listing = listing(URL + query);

      assertThat(fileNames(listing))
          .as(query)
          .containsExactly("a.c4gh", "b.c4gh", "c.c4gh", "d.c4gh");
      assertThat(listing.get("page").isNull()).isTrue();
    }
  }

  @Test
  void returnsEmptyPagesForOutOfRangePageNumbersOrZeroPageSize() throws Exception {
    for (String query :
        List.of(
            "?page=2&per_page=2",
            "?page=0&per_page=0",
            "?page=" + Long.MAX_VALUE + "&per_page=50000")) {
      JsonNode listing = listing(URL + query);

      assertThat(fileNames(listing)).as(query).isEmpty();
      assertThat(listing.get("page").isNull()).isTrue();
    }
  }

  @Test
  void anEmptyInboxListsNothing() throws Exception {
    JsonNode listing = listing(EMPTY_INBOX_URL + "?page=0&per_page=2");

    assertThat(fileNames(listing)).isEmpty();
    assertThat(listing.get("page").isNull()).isTrue();
  }

  @Test
  void rejectsInvalidPaginationParameters() {
    for (String query :
        List.of("?page=0&per_page=50001", "?page=-1", "?page=x", "?page=0&per_page=x")) {
      assertThat(get(URL + query).getStatusCode()).as(query).isEqualTo(HttpStatus.BAD_REQUEST);
    }
  }

  private ResponseEntity<String> get(String path) {
    var headers = new HttpHeaders();
    headers.setBearerAuth("validToken");
    return restTemplate.exchange(path, HttpMethod.GET, new HttpEntity<>(headers), String.class);
  }

  private JsonNode listing(String path) throws Exception {
    ResponseEntity<String> response = get(path);
    assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
    return new ObjectMapper().readTree(response.getBody());
  }

  private static List<String> fileNames(JsonNode listing) {
    return listing.get("files").valueStream().map(file -> file.get("filename").asString()).toList();
  }
}
