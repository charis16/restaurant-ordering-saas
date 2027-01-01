package uploads

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Storage is the menu image object backend. Menu business logic only ever talks
// to Service, so the local development backend can be replaced by a Cloudflare
// R2 one without touching the menu domain (ADR-014).
type Storage interface {
	// PublicURL returns the read URL for an object key, or "" when no public
	// base URL is configured.
	PublicURL(key string) string
	// Put stores the object bytes under key.
	Put(ctx context.Context, key string, data io.Reader) error
	// Open returns a stored object and its content type. Backends that let
	// another host serve reads return ErrNotServable.
	Open(key string) (io.ReadSeekCloser, string, error)
}

// Errors returned by storage backends; Service maps them to application errors.
var (
	ErrInvalidKey  = errors.New("uploads: invalid object key")
	ErrNotFound    = errors.New("uploads: object not found")
	ErrNotServable = errors.New("uploads: reads are not served by this API")
)

// keyUUID matches the canonical UUID form used for the tenant, outlet and object
// ids inside an object key.
const keyUUID = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

// storageKey matches exactly the keys MenuImageKey, LogoKey, PlatformLogoKey and
// AvatarKey generate. Public image serving accepts nothing else, so a request can
// never select an arbitrary filesystem path (SECURITY.md §8).
var storageKey = regexp.MustCompile(
	`^(?:tenants/` + keyUUID + `/(?:outlets/` + keyUUID + `/menu/|logo/)|platform/logo/|users/` + keyUUID + `/avatar/)` +
		keyUUID + `\.(?:jpg|png|webp)$`)

// IsStorageKey reports whether key is a well-formed menu image, merchant logo,
// platform logo, or user avatar object key.
func IsStorageKey(key string) bool { return storageKey.MatchString(key) }

// servedTypes maps a stored file extension to the content type it is served
// with. The extension is derived from the image itself, never from a client
// supplied file name.
var servedTypes = map[string]string{
	".jpg":  "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
}

// LocalStore keeps menu images as files under a directory. Keys are validated
// before they reach the filesystem, so a stored object can never sit outside
// the configured root.
type LocalStore struct {
	root     string
	baseURL  string
	rootPath string
}

// NewLocalStore builds a local filesystem store rooted at dir.
func NewLocalStore(dir, baseURL string) *LocalStore {
	root := filepath.Clean(dir)
	return &LocalStore{
		root:     root,
		baseURL:  strings.TrimRight(baseURL, "/"),
		rootPath: root + string(os.PathSeparator),
	}
}

// PublicURL returns the read URL for an object key.
func (s *LocalStore) PublicURL(key string) string {
	if s.baseURL == "" || key == "" {
		return ""
	}
	return s.baseURL + "/" + key
}

// Put writes data to key, creating parent directories. The object is written to
// a temporary file and renamed into place, so a reader never observes a
// half-written image.
func (s *LocalStore) Put(_ context.Context, key string, data io.Reader) error {
	path, err := s.path(key)
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("uploads: create image directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".incoming-*")
	if err != nil {
		return fmt.Errorf("uploads: create image file: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		// A no-op once the object has been renamed into place.
		_ = os.Remove(tmp.Name())
	}()

	if _, err := io.Copy(tmp, data); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("uploads: write image: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("uploads: publish image: %w", err)
	}

	return nil
}

// Open returns the stored image for key together with the content type it is
// served with.
func (s *LocalStore) Open(key string) (io.ReadSeekCloser, string, error) {
	path, err := s.path(key)
	if err != nil {
		return nil, "", err
	}

	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "", ErrNotFound
		}
		return nil, "", fmt.Errorf("uploads: open image: %w", err)
	}

	return file, servedTypes[filepath.Ext(path)], nil
}

// path resolves key to a location inside the root, rejecting anything that is
// not a menu image key this API generated.
func (s *LocalStore) path(key string) (string, error) {
	if !IsStorageKey(key) {
		return "", ErrInvalidKey
	}
	path := filepath.Join(s.root, filepath.FromSlash(key))
	if !strings.HasPrefix(path, s.rootPath) {
		return "", ErrInvalidKey
	}
	return path, nil
}
