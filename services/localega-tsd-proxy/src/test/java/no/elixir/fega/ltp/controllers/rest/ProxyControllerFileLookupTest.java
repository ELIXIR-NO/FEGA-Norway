package no.elixir.fega.ltp.controllers.rest;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

import java.io.IOException;
import java.util.ArrayList;
import java.util.List;
import no.uio.ifi.tc.TSDFileAPIClient;
import no.uio.ifi.tc.model.pojo.TSDFile;
import no.uio.ifi.tc.model.pojo.TSDFiles;
import no.uio.ifi.tc.model.pojo.Token;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.test.util.ReflectionTestUtils;

class ProxyControllerFileLookupTest {

  private static final String BEARER = "Bearer aai-token";
  private static final String TSD_TOKEN = "tsd-token";

  private TSDFileAPIClient tsd;
  private ProxyController controller;

  @BeforeEach
  void setUp() throws IOException {
    tsd = mock(TSDFileAPIClient.class);
    controller = new ProxyController();
    ReflectionTestUtils.setField(controller, "tsdFileAPIClient", tsd);
    ReflectionTestUtils.setField(controller, "tokenType", "elixir");
    ReflectionTestUtils.setField(controller, "oidcType", "fega");
    ReflectionTestUtils.setField(controller, "tsdAppId", "ega");
    ReflectionTestUtils.setField(controller, "tsdAppOutId", "egaout");
    ReflectionTestUtils.setField(controller, "fileLookupEnabled", true);
    Token token = new Token();
    token.setToken(TSD_TOKEN);
    when(tsd.getToken(anyString(), anyString(), anyString())).thenReturn(token);
  }

  @Test
  void answersWithTheOneFileWithoutListing() throws IOException {
    TSDFiles found = lookup(200, file("a.c4gh"));
    when(tsd.findFile(TSD_TOKEN, "ega", "a.c4gh")).thenReturn(found);

    ResponseEntity<?> response = controller.getFiles(BEARER, true, 0, 50000, "a.c4gh");

    assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
    assertThat(response.getBody()).isSameAs(found);
    verify(tsd, never()).listFiles(anyString(), anyString(), anyInt(), anyInt());
  }

  @Test
  void answersWithNoFilesWhenTsdHasNoSuchFileOrFolder() throws IOException {
    when(tsd.findFile(TSD_TOKEN, "ega", "a.c4gh")).thenReturn(lookup(404));

    ResponseEntity<?> response = controller.getFiles(BEARER, true, 0, 50000, "a.c4gh");

    assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
    assertThat(((TSDFiles) response.getBody()).getFiles()).isEmpty();
    verify(tsd, never()).listFiles(anyString(), anyString(), anyInt(), anyInt());
  }

  @Test
  void fallsBackToTheListingWhenTsdRefusesTheLookup() throws IOException {
    when(tsd.findFile(TSD_TOKEN, "ega", "a.c4gh")).thenReturn(lookup(405));
    TSDFiles listing = lookup(200, file("a.c4gh"), file("b.c4gh"));
    when(tsd.listFiles(TSD_TOKEN, "ega", 2, 100)).thenReturn(listing);

    ResponseEntity<?> response = controller.getFiles(BEARER, true, 2, 100, "a.c4gh");

    assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
    assertThat(response.getBody()).isSameAs(listing);
  }

  @Test
  void fallsBackToTheListingWhenTheLookupFails() throws IOException {
    when(tsd.findFile(any(), any(), any())).thenThrow(new IOException("connection reset"));
    TSDFiles listing = lookup(200, file("a.c4gh"));
    when(tsd.listFiles(TSD_TOKEN, "ega", 0, 50000)).thenReturn(listing);

    ResponseEntity<?> response = controller.getFiles(BEARER, true, 0, 50000, "a.c4gh");

    assertThat(response.getBody()).isSameAs(listing);
  }

  @Test
  void fallsBackToTheListingForANameThatIsNotAPathSegment() throws IOException {
    when(tsd.findFile(TSD_TOKEN, "ega", ".."))
        .thenThrow(new IllegalArgumentException("File name is not a single path segment"));
    TSDFiles listing = lookup(200);
    when(tsd.listFiles(TSD_TOKEN, "ega", 0, 50000)).thenReturn(listing);

    ResponseEntity<?> response = controller.getFiles(BEARER, true, 0, 50000, "..");

    assertThat(response.getBody()).isSameAs(listing);
  }

  @Test
  void listsAsBeforeWithoutAFileName() throws IOException {
    TSDFiles listing = lookup(200, file("a.c4gh"));
    when(tsd.listFiles(TSD_TOKEN, "ega", 0, 50000)).thenReturn(listing);

    ResponseEntity<?> response = controller.getFiles(BEARER, true, 0, 50000, null);

    assertThat(response.getBody()).isSameAs(listing);
    verify(tsd, never()).findFile(any(), any(), any());
  }

  @Test
  void listsWithoutAskingTsdForTheOneFileWhenTheLookupIsOff() throws IOException {
    ReflectionTestUtils.setField(controller, "fileLookupEnabled", false);
    TSDFiles listing = lookup(200, file("a.c4gh"), file("b.c4gh"));
    when(tsd.listFiles(TSD_TOKEN, "ega", 2, 100)).thenReturn(listing);

    ResponseEntity<?> response = controller.getFiles(BEARER, true, 2, 100, "a.c4gh");

    assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
    assertThat(response.getBody()).isSameAs(listing);
    verify(tsd, never()).findFile(any(), any(), any());
  }

  @Test
  void looksUpTheOutboxWhenAskedFor() throws IOException {
    when(tsd.findFile(TSD_TOKEN, "egaout", "a.c4gh")).thenReturn(lookup(200, file("a.c4gh")));

    controller.getFiles(BEARER, false, 0, 50000, "a.c4gh");

    verify(tsd).findFile(TSD_TOKEN, "egaout", "a.c4gh");
  }

  private static TSDFiles lookup(int status, TSDFile... files) {
    TSDFiles tsdFiles = new TSDFiles();
    tsdFiles.setStatusCode(status);
    tsdFiles.setFiles(new ArrayList<>(List.of(files)));
    return tsdFiles;
  }

  private static TSDFile file(String name) {
    TSDFile file = new TSDFile();
    file.setFileName(name);
    return file;
  }
}
