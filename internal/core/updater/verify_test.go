package updater

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/command/commandtest"
)

// newArchive is a valid release archive whose executable holds exe.
func newArchive(t *testing.T, exe string) []byte {
	t.Helper()
	return archive(t,
		entry{name: "frankenmanager/", dir: true},
		entry{name: "frankenmanager/frankenmanager", body: exe, mode: 0o755},
	)
}

// refused runs an update that must fail: it checks the last log line and
// that the installed executable is still the old one.
func refused(t *testing.T, u *Updater, log *commandtest.Log, wantLast string) {
	t.Helper()
	if u.Update(context.Background(), false) {
		t.Fatal("update succeeded")
	}
	if got := log.Lines[len(log.Lines)-1]; !strings.HasPrefix(got, wantLast) {
		t.Errorf("last log line = %q, want prefix %q", got, wantLast)
	}
	if got := installed(t, filepath.Dir(u.Exe)); !mapsEqual(got, map[string]string{BundleName: "old exe"}) {
		t.Errorf("installed: %v", got)
	}
}

// requested reports whether the fake GitHub was asked rawURL.
func requested(f *fakeHTTP, rawURL string) bool {
	return slices.ContainsFunc(f.requests, func(r *http.Request) bool { return r.URL.String() == rawURL })
}

func redirect(location string) *http.Response {
	return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {location}},
		Body: io.NopCloser(strings.NewReader(""))}
}

// A release is never downloaded in clear, nor through a redirect to http.
func TestUpdateRequiresHTTPS(t *testing.T) {
	for name, tc := range map[string]struct {
		archiveURL, sumsURL string
		responses           map[string]*http.Response
		last                string
		never               string
	}{
		"http archive": {
			archiveURL: "http://dl.test/a.tar.gz", sumsURL: checksumsURL,
			last:  "error: Download failed: refusing http://dl.test/a.tar.gz: release downloads must use https",
			never: "http://dl.test/a.tar.gz",
		},
		"http checksums": {
			archiveURL: downloadURL, sumsURL: "http://dl.test/SHA256SUMS.txt",
			last:  "error: Update failed: Could not download SHA256SUMS.txt: refusing http://dl.test/SHA256SUMS.txt",
			never: "http://dl.test/SHA256SUMS.txt",
		},
		"redirect to http": {
			archiveURL: downloadURL, sumsURL: checksumsURL,
			responses: map[string]*http.Response{downloadURL: redirect("http://dl.test/evil.tar.gz")},
			last:      "error: Download failed: ",
			never:     "http://dl.test/evil.tar.gz",
		},
	} {
		t.Run(name, func(t *testing.T) {
			u, f, log := newUpdater(t)
			writeFiles(t, filepath.Dir(u.Exe), map[string]string{BundleName: "old exe"})
			f.responses[apiURL] = respond(200, releaseWith("v1.3.0", map[string]string{
				archiveName: tc.archiveURL, ChecksumsName: tc.sumsURL}))
			body := newArchive(t, "new exe")
			f.responses[tc.archiveURL] = respond(200, body)
			f.responses[tc.sumsURL] = respond(200, checksums(body))
			f.responses["http://dl.test/evil.tar.gz"] = respond(200, body)
			for k, v := range tc.responses {
				f.responses[k] = v
			}
			refused(t, u, log, tc.last)
			if requested(f, tc.never) {
				t.Errorf("%s was requested", tc.never)
			}
			if name == "redirect to http" && !strings.Contains(log.Lines[len(log.Lines)-1], "refusing the redirect to http://dl.test/evil.tar.gz") {
				t.Errorf("log = %v", log.Lines)
			}
		})
	}
}

// GitHub serves its assets through a redirect to another https host.
func TestUpdateFollowsHTTPSRedirects(t *testing.T) {
	u, f, log := newUpdater(t)
	newRelease(t, u, f)
	body := newArchive(t, "new exe")
	f.responses[downloadURL] = redirect("https://objects.test/archive")
	f.responses["https://objects.test/archive"] = respond(200, body)
	if !u.Update(context.Background(), false) {
		t.Fatalf("update failed: %v", log.Lines)
	}
	if got := installed(t, filepath.Dir(u.Exe)); got[BundleName] != "new exe" {
		t.Errorf("installed: %v", got)
	}
}

// Without a checksum that matches, nothing is installed: a missing
// SHA256SUMS.txt or line is not skipped.
func TestUpdateRequiresAMatchingChecksum(t *testing.T) {
	t.Run("mismatch", func(t *testing.T) {
		u, f, log := newUpdater(t)
		newRelease(t, u, f)
		f.responses[downloadURL] = respond(200, newArchive(t, "tampered exe"))
		refused(t, u, log, "error: Update failed: Checksum mismatch for "+archiveName+
			": the download is corrupted or was tampered with. Nothing was installed.")
	})
	t.Run("no SHA256SUMS.txt in the release", func(t *testing.T) {
		u, f, log := newUpdater(t)
		newRelease(t, u, f)
		f.responses[apiURL] = respond(200, releaseWith("v1.3.0", map[string]string{archiveName: downloadURL}))
		refused(t, u, log, "error: Update failed: The release 1.3.0 publishes no SHA256SUMS.txt: "+
			"its archive cannot be verified, update cancelled.")
		if requested(f, downloadURL) {
			t.Error("unverifiable archive downloaded")
		}
	})
	t.Run("SHA256SUMS.txt not found", func(t *testing.T) {
		u, f, log := newUpdater(t)
		newRelease(t, u, f)
		delete(f.responses, checksumsURL)
		refused(t, u, log, "error: Update failed: Could not download SHA256SUMS.txt: HTTP Error 404: Not Found")
	})
	t.Run("no line for the archive", func(t *testing.T) {
		u, f, log := newUpdater(t)
		newRelease(t, u, f)
		f.responses[checksumsURL] = respond(200, []byte(strings.Repeat("0", 64)+"  frankenmanager-linux-x86_64.tar.gz\n"))
		refused(t, u, log, "error: Update failed: SHA256SUMS.txt has no checksum for "+archiveName+": update cancelled.")
	})
}

// With a release public key, SHA256SUMS.txt is only trusted once its
// signature verifies.
func TestUpdateVerifiesTheChecksumsSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	// sign signs data as the checksums of version, as cmd/release sign does
	sign := func(key ed25519.PrivateKey, version string, data []byte) []byte {
		return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, SignedRelease(version, data))) + "\n")
	}
	signed := map[string]string{archiveName: downloadURL, ChecksumsName: checksumsURL, SignatureName: signatureURL}
	invalid := "error: Update failed: Invalid signature of SHA256SUMS.txt: the release was not signed by FrankenManager, update cancelled."

	// setup publishes a release of "new exe" with its checksums, signed by priv
	setup := func(t *testing.T) (*Updater, *fakeHTTP, *commandtest.Log, []byte) {
		u, f, log := newUpdater(t)
		newRelease(t, u, f)
		u.PublicKey = base64.StdEncoding.EncodeToString(pub)
		f.responses[apiURL] = respond(200, releaseWith("v1.3.0", signed))
		sums := checksums(newArchive(t, "new exe"))
		f.responses[signatureURL] = respond(200, sign(priv, "1.3.0", sums))
		return u, f, log, sums
	}

	t.Run("valid", func(t *testing.T) {
		u, _, log, _ := setup(t)
		if !u.Update(context.Background(), false) {
			t.Fatalf("update failed: %v", log.Lines)
		}
		if got := installed(t, filepath.Dir(u.Exe)); got[BundleName] != "new exe" {
			t.Errorf("installed: %v", got)
		}
	})
	t.Run("not signed", func(t *testing.T) {
		u, f, log, _ := setup(t)
		f.responses[apiURL] = respond(200, releaseJSON("v1.3.0"))
		refused(t, u, log, "error: Update failed: The release 1.3.0 is not signed (no SHA256SUMS.txt.sig): update cancelled.")
		if requested(f, downloadURL) {
			t.Error("unverified archive downloaded")
		}
	})
	t.Run("signed by another key", func(t *testing.T) {
		u, f, log, sums := setup(t)
		f.responses[signatureURL] = respond(200, sign(otherPriv, "1.3.0", sums))
		refused(t, u, log, invalid)
	})
	t.Run("signed for another version", func(t *testing.T) {
		// The genuine, signed assets of 1.2.0 published again as 1.3.0
		u, f, log, sums := setup(t)
		f.responses[signatureURL] = respond(200, sign(priv, "1.2.0", sums))
		refused(t, u, log, invalid)
		if requested(f, downloadURL) {
			t.Error("archive downloaded under another version")
		}
	})
	t.Run("checksums replaced", func(t *testing.T) {
		// The archive and its checksums both swapped, the signature kept
		u, f, log, _ := setup(t)
		publish(f, newArchive(t, "evil exe"))
		refused(t, u, log, invalid)
	})
	t.Run("garbage signature", func(t *testing.T) {
		u, f, log, _ := setup(t)
		f.responses[signatureURL] = respond(200, []byte("not base64!"))
		refused(t, u, log, invalid)
	})
	// No key in this build: not checked, said only with --verbose
	t.Run("no key, verbose", func(t *testing.T) {
		u, f, log, _ := setup(t)
		u.PublicKey, u.Verbose = "", true
		if !u.Update(context.Background(), false) {
			t.Fatalf("update failed: %v", log.Lines)
		}
		want := "warning: This build has no release public key: the signature of SHA256SUMS.txt is not checked."
		if !slices.Contains(log.Lines, want) || requested(f, signatureURL) {
			t.Errorf("log = %v", log.Lines)
		}
	})
}
