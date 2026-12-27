package ovirt

import (
	"bytes"
	"encoding/binary"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func qcowImage(virtualSize uint64) []byte {
	image := make([]byte, 1000)
	copy(image, "QFI\xfb")
	binary.BigEndian.PutUint64(image[24:], virtualSize)
	return image
}

func TestOpenSourceImage(t *testing.T) {
	// downloads go to a directory of the test
	t.Setenv("TMPDIR", t.TempDir())
	dir := t.TempDir()
	qcow, raw, empty := filepath.Join(dir, "a b.qcow2"), filepath.Join(dir, "raw"), filepath.Join(dir, "empty")
	for path, content := range map[string][]byte{qcow: qcowImage(1 << 30), raw: bytes.Repeat([]byte("x"), 1000), empty: nil} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()

	for _, tc := range []struct {
		name, source string
		size         int64
		virtualSize  int64
		format       ovirtsdk4.DiskFormat
	}{
		{"path", qcow, 1000, 1 << 30, ovirtsdk4.DISKFORMAT_COW},
		{"file URL", "file://" + filepath.Join(dir, "a%20b.qcow2"), 1000, 1 << 30, ovirtsdk4.DISKFORMAT_COW},
		{"http", server.URL + "/a%20b.qcow2", 1000, 1 << 30, ovirtsdk4.DISKFORMAT_COW},
		{"raw", raw, 1000, 1024, ovirtsdk4.DISKFORMAT_RAW},
	} {
		t.Run(tc.name, func(t *testing.T) {
			image, err := openSourceImage(t.Context(), tc.source)
			if err != nil {
				t.Fatal(err)
			}
			if image.size != tc.size || image.virtualSize != tc.virtualSize || image.format != tc.format {
				t.Fatalf("unexpected image: %+v", image)
			}
			path, temporary := image.file.Name(), image.temporary
			image.Close()
			if _, err := os.Stat(path); os.IsNotExist(err) != temporary {
				t.Fatalf("temporary: %v, stat after close: %v", temporary, err)
			}
		})
	}
	for name, source := range map[string]string{"404": server.URL + "/missing", "empty": empty, "missing": dir + "/missing"} {
		t.Run(name, func(t *testing.T) {
			if _, err := openSourceImage(t.Context(), source); err == nil {
				t.Fatal("an error is expected")
			}
		})
	}
	if left, _ := os.ReadDir(os.TempDir()); len(left) > 0 {
		t.Fatalf("temporary files are left: %v", left)
	}
}

func TestUploadToImageio(t *testing.T) {
	var got []byte
	mux := http.NewServeMux()
	mux.HandleFunc("OPTIONS /good", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("PUT /good", func(_ http.ResponseWriter, r *http.Request) {
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(r.Body)
		got = b.Bytes()
	})
	mux.HandleFunc("PUT /refused", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no ticket", http.StatusForbidden)
	})
	server := httptest.NewTLSServer(mux)
	defer server.Close()

	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	config, err := newTLSConfig(false, "", string(ca))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: config}}
	transfer := func(host, proxy string) *ovirtsdk4.ImageTransfer {
		return ovirtsdk4.NewImageTransferBuilder().TransferUrl(host).ProxyUrl(proxy).MustBuild()
	}

	if u, err := detectUploadURL(t.Context(), client, transfer(server.URL+"/missing", server.URL+"/good")); err != nil || u != server.URL+"/good" {
		t.Fatalf("the proxy is expected, got %q, %v", u, err)
	}
	if u, err := detectUploadURL(t.Context(), client, transfer(server.URL+"/missing", server.URL+"/missing")); err == nil {
		t.Fatalf("an error is expected, got %q", u)
	}
	untrusted, err := newTLSConfig(false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if u, err := detectUploadURL(t.Context(), &http.Client{Transport: &http.Transport{TLSClientConfig: untrusted}}, transfer(server.URL+"/good", "")); err == nil {
		t.Fatalf("an unknown certificate is accepted for %q", u)
	}

	path := filepath.Join(t.TempDir(), "image")
	content := qcowImage(1 << 20)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	for url, wantErr := range map[string]bool{"/good": false, "/refused": true} {
		image, err := openSourceImage(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if err := putImage(t.Context(), client, server.URL+url, image); (err != nil) != wantErr {
			t.Errorf("%s: %v", url, err)
		}
		image.Close()
	}
	if !bytes.Equal(got, content) {
		t.Errorf("uploaded %d bytes of %d", len(got), len(content))
	}
}
