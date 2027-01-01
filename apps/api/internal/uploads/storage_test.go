package uploads

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testTenant = "11111111-1111-4111-8111-111111111111"
	testOutlet = "22222222-2222-4222-8222-222222222222"
	testObject = "33333333-3333-4333-8333-333333333333"
	testKey    = "tenants/" + testTenant + "/outlets/" + testOutlet + "/menu/" + testObject + ".png"
)

func TestIsStorageKey(t *testing.T) {
	for _, key := range []string{
		testKey,
		strings.TrimSuffix(testKey, ".png") + ".jpg",
		strings.TrimSuffix(testKey, ".png") + ".webp",
	} {
		if !IsStorageKey(key) {
			t.Errorf("IsStorageKey(%q) = false, want true", key)
		}
	}

	for _, key := range []string{
		"",
		"tenants/not-a-uuid/outlets/" + testOutlet + "/menu/" + testObject + ".png",
		"tenants/" + testTenant + "/outlets/" + testOutlet + "/menu/not-a-uuid.png",
		strings.TrimSuffix(testKey, ".png") + ".gif",
		testKey + "/../secret.txt",
		testKey + ".png",
		"/etc/passwd",
		"../../etc/passwd",
		"tenants/" + testTenant + "/outlets/" + testOutlet + "/menu/" + testObject + ".png/extra",
	} {
		if IsStorageKey(key) {
			t.Errorf("IsStorageKey(%q) = true, want false", key)
		}
	}
}

func TestLocalStoreRoundTrip(t *testing.T) {
	root := t.TempDir()
	store := NewLocalStore(root, "http://localhost/api/v1/public/uploads/")

	content := []byte("\x89PNG\r\n\x1a\npng body")
	if err := store.Put(context.Background(), testKey, bytes.NewReader(content)); err != nil {
		t.Fatalf("Put: %v", err)
	}

	reader, contentType, err := store.Open(testKey)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer reader.Close()

	if contentType != "image/png" {
		t.Errorf("contentType = %q, want image/png", contentType)
	}
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read stored image: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Errorf("content = %q, want %q", got, content)
	}

	path := filepath.Join(root, filepath.FromSlash(testKey))
	if _, err := os.Stat(path); err != nil {
		t.Errorf("stored file %s missing: %v", path, err)
	}

	want := "http://localhost/api/v1/public/uploads/" + testKey
	if url := store.PublicURL(testKey); url != want {
		t.Errorf("PublicURL = %q, want %q", url, want)
	}
}

func TestLocalStoreOpenRejectsUnknownAndForeignKeys(t *testing.T) {
	store := NewLocalStore(t.TempDir(), "http://localhost/api/v1/public/uploads")

	if _, _, err := store.Open(testKey); !errors.Is(err, ErrNotFound) {
		t.Errorf("open missing object: err = %v, want ErrNotFound", err)
	}
	if _, _, err := store.Open("/etc/passwd"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("open absolute path: err = %v, want ErrInvalidKey", err)
	}
	if _, _, err := store.Open("../../etc/passwd"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("open traversing path: err = %v, want ErrInvalidKey", err)
	}
}

func TestLocalStorePutRejectsInvalidKey(t *testing.T) {
	root := t.TempDir()
	store := NewLocalStore(root, "http://localhost/api/v1/public/uploads")

	err := store.Put(context.Background(), "../../escape/secret.png", strings.NewReader("x"))
	if !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("Put: err = %v, want ErrInvalidKey", err)
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read store root: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("store root = %v, want nothing written", entries)
	}
}
