// Package uploads stores menu images behind the Storage interface (ADR-014).
//
// Development keeps images on the API's filesystem ("local"); a Cloudflare R2
// backend can be added later without touching the menu domain. Object keys are
// generated server-side and namespaced by tenant and outlet, so an upload can
// never overwrite another tenant's object and a merchant can never attach an
// object they do not own (SECURITY.md §8).
package uploads

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/audit"
	"github.com/restaurant-saas/api/internal/config"
	"github.com/restaurant-saas/api/internal/db"
	"github.com/restaurant-saas/api/internal/db/sqlc"
	"github.com/restaurant-saas/api/internal/outlets"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// MaxImageBytes caps menu image uploads at 5 MiB.
const MaxImageBytes = 5 << 20

// LocalUploadRoute is the merchant route that receives the file when images are
// stored on the local filesystem. Presign returns it (prefixed with the API
// version and the merchant scope) so the client uploads to the URL it was
// issued, exactly like the presigned R2 PUT URL.
const LocalUploadRoute = "/uploads/menu-image"

// LocalLogoUploadRoute is the local filesystem counterpart for the merchant
// logo: it is tenant-scoped rather than outlet-scoped.
const LocalLogoUploadRoute = "/uploads/logo"

// LocalPlatformLogoUploadRoute is the local filesystem counterpart for the
// platform branding logo: it is platform-scoped, not tenant-scoped.
const LocalPlatformLogoUploadRoute = "/uploads/platform-logo"

// LocalAvatarUploadRoute is the local filesystem counterpart for a user avatar:
// it is user-scoped, so it carries no tenant.
const LocalAvatarUploadRoute = "/uploads/avatar"

// allowedImageTypes maps accepted MIME types to the file extension used in the
// object key. The extension is always derived from the MIME type, never from the
// client-supplied file name.
var allowedImageTypes = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
}

// Deps are the uploads service dependencies.
type Deps struct {
	Queries *sqlc.Queries
	Audit   *audit.Writer
	Storage config.StorageConfig
}

// Service stores menu images. When storage is not configured the service stays
// disabled and reports SERVICE_UNAVAILABLE instead of failing the boot, so local
// and CI environments need no storage credentials.
type Service struct {
	queries *sqlc.Queries
	audit   *audit.Writer
	// storage is the local filesystem backend; nil for R2 and disabled.
	storage Storage
	// presigner signs direct-to-R2 uploads; nil unless the driver is "r2".
	presigner  *s3.PresignClient
	bucket     string
	publicBase string
	ttl        time.Duration
}

// NewService constructs the uploads service.
func NewService(deps Deps) *Service {
	service := &Service{
		queries:    deps.Queries,
		audit:      deps.Audit,
		bucket:     deps.Storage.Bucket,
		publicBase: deps.Storage.PublicBaseURL,
		ttl:        deps.Storage.UploadURLTTL,
	}

	switch {
	case deps.Storage.IsLocal():
		service.storage = NewLocalStore(deps.Storage.UploadDir, deps.Storage.UploadBaseURL)
	case deps.Storage.Driver == "r2":
		client := s3.NewFromConfig(aws.Config{
			Region:      "auto",
			Credentials: credentials.NewStaticCredentialsProvider(deps.Storage.AccessKeyID, deps.Storage.SecretKey, ""),
		}, func(options *s3.Options) {
			options.BaseEndpoint = aws.String(deps.Storage.Endpoint())
			// R2 requires path-style addressing.
			options.UsePathStyle = true
		})
		service.presigner = s3.NewPresignClient(client)
	}

	return service
}

// Enabled reports whether image uploads are configured in this environment.
func (s *Service) Enabled() bool { return s.storage != nil || s.presigner != nil }

// Upload tells the client how to upload the file it asked to store: either a
// presigned PUT URL (R2) or the API route that receives the bytes (local).
type Upload struct {
	UploadURL string            `json:"uploadUrl"`
	Method    string            `json:"method"`
	ObjectKey string            `json:"objectKey"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expiresAt"`
	PublicURL string            `json:"publicUrl,omitempty"`
}

// PresignInput describes a requested menu image upload.
type PresignInput struct {
	OutletID    string
	ContentType string
	SizeBytes   int64
}

// Presign authorizes the caller for the outlet and returns how to upload the
// file for a server-generated object key.
func (s *Service) Presign(ctx context.Context, scope *tenantcontext.Scope, userID string, input PresignInput) (Upload, error) {
	if !s.Enabled() {
		return Upload{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	extension, err := validateImageUpload(input.ContentType, input.SizeBytes)
	if err != nil {
		return Upload{}, err
	}

	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, input.OutletID)
	if err != nil {
		return Upload{}, err
	}

	objectID, err := newObjectID()
	if err != nil {
		return Upload{}, apperr.Internal(err)
	}
	objectKey := MenuImageKey(db.UUIDString(outlet.TenantID), db.UUIDString(outlet.ID), objectID+"."+extension)

	// Local storage: the API receives the bytes itself, so the client uploads to
	// the route it was issued with the key the API generated.
	if s.presigner == nil {
		return Upload{
			UploadURL: "/merchant" + LocalUploadRoute +
				"?outletId=" + url.QueryEscape(input.OutletID) + "&key=" + url.QueryEscape(objectKey),
			Method:    http.MethodPost,
			ObjectKey: objectKey,
			PublicURL: s.PublicURL(objectKey),
		}, nil
	}

	upload, err := s.presignPut(ctx, objectKey, input.ContentType)
	if err != nil {
		return Upload{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    outlet.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionMenuImagePresigned,
		EntityType:  "menu_image",
		Metadata:    map[string]any{"outletId": db.UUIDString(outlet.ID), "objectKey": objectKey},
	})

	return upload, nil
}

// presignPut signs a direct-to-storage PUT for a server-generated object key.
// It is only called once the caller has established that a presigner exists, so
// it never has to model the local-storage case.
func (s *Service) presignPut(ctx context.Context, objectKey, contentType string) (Upload, error) {
	presigned, err := s.presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(objectKey),
		ContentType: aws.String(strings.ToLower(strings.TrimSpace(contentType))),
	}, func(options *s3.PresignOptions) {
		options.Expires = s.ttl
	})
	if err != nil {
		return Upload{}, apperr.Internal(err)
	}

	headers := make(map[string]string, len(presigned.SignedHeader))
	for name, values := range presigned.SignedHeader {
		if len(values) > 0 {
			headers[name] = values[0]
		}
	}

	return Upload{
		UploadURL: presigned.URL,
		Method:    presigned.Method,
		ObjectKey: objectKey,
		Headers:   headers,
		ExpiresAt: time.Now().Add(s.ttl).UTC(),
		PublicURL: s.PublicURL(objectKey),
	}, nil
}

// PresignLogoInput describes a requested image upload that is not outlet-scoped.
// The tenant or user it belongs to is already the validated scope, so no outlet
// is involved. It is shared by the merchant logo, the platform logo, and the
// user avatar flows.
type PresignLogoInput struct {
	ContentType string
	SizeBytes   int64
}

// PresignLogo returns how to upload a merchant logo for a server-generated
// object key. The key is scoped to the caller's validated tenant, so one tenant
// can never write into another's logo namespace.
func (s *Service) PresignLogo(ctx context.Context, scope *tenantcontext.Scope, userID string, input PresignLogoInput) (Upload, error) {
	if !s.Enabled() {
		return Upload{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	extension, err := validateImageUpload(input.ContentType, input.SizeBytes)
	if err != nil {
		return Upload{}, err
	}

	objectID, err := newObjectID()
	if err != nil {
		return Upload{}, apperr.Internal(err)
	}
	objectKey := LogoKey(scope.TenantID, objectID+"."+extension)

	if s.presigner == nil {
		return Upload{
			UploadURL: "/merchant" + LocalLogoUploadRoute + "?key=" + url.QueryEscape(objectKey),
			Method:    http.MethodPost,
			ObjectKey: objectKey,
			PublicURL: s.PublicURL(objectKey),
		}, nil
	}

	upload, err := s.presignPut(ctx, objectKey, input.ContentType)
	if err != nil {
		return Upload{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	tenantID, _ := db.ParseUUID(scope.TenantID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLogoPresigned,
		EntityType:  "tenant_logo",
		Metadata:    map[string]any{"objectKey": objectKey},
	})

	return upload, nil
}

// PresignPlatformLogo returns how to upload a platform branding logo for a
// server-generated object key. It carries no tenant: the branding belongs to
// the platform, and the route is already gated behind RequirePlatformAdmin.
func (s *Service) PresignPlatformLogo(ctx context.Context, userID string, input PresignLogoInput) (Upload, error) {
	if !s.Enabled() {
		return Upload{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	extension, err := validateImageUpload(input.ContentType, input.SizeBytes)
	if err != nil {
		return Upload{}, err
	}

	objectID, err := newObjectID()
	if err != nil {
		return Upload{}, apperr.Internal(err)
	}
	objectKey := PlatformLogoKey(objectID + "." + extension)

	if s.presigner == nil {
		return Upload{
			UploadURL: "/platform" + LocalPlatformLogoUploadRoute + "?key=" + url.QueryEscape(objectKey),
			Method:    http.MethodPost,
			ObjectKey: objectKey,
			PublicURL: s.PublicURL(objectKey),
		}, nil
	}

	upload, err := s.presignPut(ctx, objectKey, input.ContentType)
	if err != nil {
		return Upload{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		ActorUserID: actorID,
		Action:      audit.ActionPlatformLogoPresigned,
		EntityType:  "platform_logo",
		Metadata:    map[string]any{"objectKey": objectKey},
	})

	return upload, nil
}

// PresignAvatar returns how to upload a user avatar for a server-generated
// object key. The key is scoped to the caller's own user id, so one user can
// never write into another's avatar namespace. It carries no tenant: an avatar
// belongs to a person rather than to a business.
func (s *Service) PresignAvatar(ctx context.Context, userID string, input PresignLogoInput) (Upload, error) {
	if !s.Enabled() {
		return Upload{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	extension, err := validateImageUpload(input.ContentType, input.SizeBytes)
	if err != nil {
		return Upload{}, err
	}

	objectID, err := newObjectID()
	if err != nil {
		return Upload{}, apperr.Internal(err)
	}
	objectKey := AvatarKey(userID, objectID+"."+extension)

	if s.presigner == nil {
		return Upload{
			UploadURL: "/auth" + LocalAvatarUploadRoute + "?key=" + url.QueryEscape(objectKey),
			Method:    http.MethodPost,
			ObjectKey: objectKey,
			PublicURL: s.PublicURL(objectKey),
		}, nil
	}

	upload, err := s.presignPut(ctx, objectKey, input.ContentType)
	if err != nil {
		return Upload{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		ActorUserID: actorID,
		Action:      audit.ActionAvatarPresigned,
		EntityType:  "user_avatar",
		Metadata:    map[string]any{"objectKey": objectKey},
	})

	return upload, nil
}

// validateImageUpload checks the client-declared content type and size before an
// object key is issued, returning the extension to store the object with.
func validateImageUpload(contentType string, sizeBytes int64) (string, error) {
	extension, ok := allowedImageTypes[strings.ToLower(strings.TrimSpace(contentType))]
	if !ok {
		return "", apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "contentType", Issue: "harus image/jpeg, image/png, atau image/webp"})
	}
	if sizeBytes <= 0 || sizeBytes > MaxImageBytes {
		return "", apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "sizeBytes", Issue: "harus antara 1 byte dan 5 MiB"})
	}
	return extension, nil
}

// PublicURL returns the read URL for an object key, or "" when no public base
// URL is configured. Menu business logic only ever calls this, so the storage
// backend can change without touching the menu domain (ADR-014).
func (s *Service) PublicURL(objectKey string) string {
	if objectKey == "" {
		return ""
	}
	if s.storage != nil {
		return s.storage.PublicURL(objectKey)
	}
	if s.publicBase == "" {
		return ""
	}
	return s.publicBase + "/" + objectKey
}

// SaveInput describes a local menu image the API received itself.
type SaveInput struct {
	OutletID  string
	ObjectKey string
	File      io.Reader
}

// UploadedImage is a stored menu image.
type UploadedImage struct {
	ObjectKey string `json:"objectKey"`
	ImageURL  string `json:"imageUrl,omitempty"`
}

// SaveLocal stores an image on the local filesystem. The object key was issued
// by Presign, so the bytes can only land in the caller's own tenant/outlet
// namespace. The content type and size the client claimed at presign time are
// re-validated against the actual bytes, and the extension is sniffed from the
// image itself, never trusted from a file name (SECURITY.md §8).
func (s *Service) SaveLocal(ctx context.Context, scope *tenantcontext.Scope, userID string, input SaveInput) (UploadedImage, error) {
	if s.storage == nil {
		return UploadedImage{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	outlet, err := outlets.Authorize(ctx, s.queries, scope, userID, input.OutletID)
	if err != nil {
		return UploadedImage{}, err
	}

	tenantID, outletID := db.UUIDString(outlet.TenantID), db.UUIDString(outlet.ID)
	if !IsMenuImageKey(tenantID, outletID, input.ObjectKey) || !IsStorageKey(input.ObjectKey) {
		return UploadedImage{}, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "key", Issue: "kunci gambar tidak valid"})
	}

	size, err := s.storeImage(ctx, input.ObjectKey, input.File)
	if err != nil {
		return UploadedImage{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    outlet.TenantID,
		ActorUserID: actorID,
		Action:      audit.ActionMenuImageUploaded,
		EntityType:  "menu_image",
		Metadata:    map[string]any{"outletId": outletID, "objectKey": input.ObjectKey, "sizeBytes": size},
	})

	return UploadedImage{ObjectKey: input.ObjectKey, ImageURL: s.PublicURL(input.ObjectKey)}, nil
}

// SaveLogoInput describes an image the API received itself for a non-outlet
// scope (merchant logo, platform logo, or user avatar).
type SaveLogoInput struct {
	ObjectKey string
	File      io.Reader
}

// SaveLogoLocal stores a merchant logo on the local filesystem. The key was
// issued by PresignLogo and is validated against the caller's tenant namespace,
// so one tenant can never overwrite another's logo.
func (s *Service) SaveLogoLocal(ctx context.Context, scope *tenantcontext.Scope, userID string, input SaveLogoInput) (UploadedImage, error) {
	if s.storage == nil {
		return UploadedImage{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	if !IsLogoKey(scope.TenantID, input.ObjectKey) || !IsStorageKey(input.ObjectKey) {
		return UploadedImage{}, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "key", Issue: "kunci gambar tidak valid"})
	}

	size, err := s.storeImage(ctx, input.ObjectKey, input.File)
	if err != nil {
		return UploadedImage{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	tenantID, _ := db.ParseUUID(scope.TenantID)
	s.audit.Record(ctx, audit.Entry{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      audit.ActionLogoUploaded,
		EntityType:  "tenant_logo",
		Metadata:    map[string]any{"objectKey": input.ObjectKey, "sizeBytes": size},
	})

	return UploadedImage{ObjectKey: input.ObjectKey, ImageURL: s.PublicURL(input.ObjectKey)}, nil
}

// SavePlatformLogoLocal stores a platform branding logo on the local
// filesystem. The key was issued by PresignPlatformLogo and is validated
// against the platform namespace, so a caller cannot store anywhere else.
func (s *Service) SavePlatformLogoLocal(ctx context.Context, userID string, input SaveLogoInput) (UploadedImage, error) {
	if s.storage == nil {
		return UploadedImage{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	if !IsPlatformLogoKey(input.ObjectKey) || !IsStorageKey(input.ObjectKey) {
		return UploadedImage{}, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "key", Issue: "kunci gambar tidak valid"})
	}

	size, err := s.storeImage(ctx, input.ObjectKey, input.File)
	if err != nil {
		return UploadedImage{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		ActorUserID: actorID,
		Action:      audit.ActionPlatformLogoUploaded,
		EntityType:  "platform_logo",
		Metadata:    map[string]any{"objectKey": input.ObjectKey, "sizeBytes": size},
	})

	return UploadedImage{ObjectKey: input.ObjectKey, ImageURL: s.PublicURL(input.ObjectKey)}, nil
}

// SaveAvatarLocal stores a user avatar on the local filesystem. The key was
// issued by PresignAvatar and is validated against the caller's own user
// namespace, so one user can never overwrite another's avatar.
func (s *Service) SaveAvatarLocal(ctx context.Context, userID string, input SaveLogoInput) (UploadedImage, error) {
	if s.storage == nil {
		return UploadedImage{}, apperr.Unavailable("Unggah gambar tidak tersedia pada lingkungan ini")
	}

	if !IsAvatarKey(userID, input.ObjectKey) || !IsStorageKey(input.ObjectKey) {
		return UploadedImage{}, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "key", Issue: "kunci gambar tidak valid"})
	}

	size, err := s.storeImage(ctx, input.ObjectKey, input.File)
	if err != nil {
		return UploadedImage{}, err
	}

	actorID, _ := db.ParseUUID(userID)
	s.audit.Record(ctx, audit.Entry{
		ActorUserID: actorID,
		Action:      audit.ActionAvatarUploaded,
		EntityType:  "user_avatar",
		Metadata:    map[string]any{"objectKey": input.ObjectKey, "sizeBytes": size},
	})

	return UploadedImage{ObjectKey: input.ObjectKey, ImageURL: s.PublicURL(input.ObjectKey)}, nil
}

// storeImage reads the received bytes, re-validates the size and actual image
// content, and writes them to storage. The content type is sniffed from the
// bytes and must match the key's extension, so a file named ".jpg" that is not
// a JPEG is rejected (SECURITY.md §8). It returns the stored size in bytes.
func (s *Service) storeImage(ctx context.Context, objectKey string, file io.Reader) (int, error) {
	data, err := io.ReadAll(io.LimitReader(file, MaxImageBytes+1))
	if err != nil {
		return 0, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "file", Issue: "berkas gambar tidak dapat dibaca"})
	}
	if len(data) == 0 {
		return 0, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "file", Issue: "berkas gambar wajib diisi"})
	}
	if len(data) > MaxImageBytes {
		return 0, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "file", Issue: "ukuran gambar maksimal 5 MB"})
	}

	contentType := detectImageType(data)
	if contentType == "" {
		return 0, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "file", Issue: "format gambar harus JPG, PNG, atau WebP"})
	}
	if path.Ext(objectKey) != "."+allowedImageTypes[contentType] {
		return 0, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "file", Issue: "isi berkas tidak cocok dengan ekstensi gambar"})
	}

	if err := s.storage.Put(ctx, objectKey, bytes.NewReader(data)); err != nil {
		return 0, apperr.Internal(err)
	}
	return len(data), nil
}

// Open returns a stored image for public serving. Invalid and unknown keys are
// both reported as NOT_FOUND so a caller cannot probe the filesystem, and a
// read is only ever served by the backend that stores the bytes (SECURITY.md §8).
func (s *Service) Open(key string) (io.ReadSeekCloser, string, error) {
	if s.storage == nil {
		return nil, "", apperr.NotFound("Gambar tidak ditemukan")
	}

	reader, contentType, err := s.storage.Open(key)
	switch {
	case err == nil:
		return reader, contentType, nil
	case errors.Is(err, ErrInvalidKey), errors.Is(err, ErrNotFound):
		return nil, "", apperr.NotFound("Gambar tidak ditemukan")
	case errors.Is(err, ErrNotServable):
		return nil, "", apperr.Unavailable("Layanan gambar tidak tersedia pada lingkungan ini")
	default:
		return nil, "", apperr.Internal(err)
	}
}

// detectImageType returns the accepted MIME type of the image bytes, or "" when
// the content is not a supported image.
func detectImageType(data []byte) string {
	if len(data) > 512 {
		data = data[:512]
	}
	switch contentType := http.DetectContentType(data); contentType {
	case "image/jpeg", "image/png", "image/webp":
		return contentType
	default:
		return ""
	}
}

// MenuImageKeyPrefix is the tenant/outlet namespace every menu image key must
// live under.
func MenuImageKeyPrefix(tenantID, outletID string) string {
	return "tenants/" + tenantID + "/outlets/" + outletID + "/menu/"
}

// MenuImageKey builds a menu image object key inside the tenant/outlet namespace.
func MenuImageKey(tenantID, outletID, name string) string {
	return MenuImageKeyPrefix(tenantID, outletID) + name
}

// IsMenuImageKey reports whether key is a menu image object owned by the given
// tenant and outlet. It rejects foreign and path-traversing keys so a merchant
// cannot attach an object they do not own.
func IsMenuImageKey(tenantID, outletID, key string) bool {
	rest, found := strings.CutPrefix(key, MenuImageKeyPrefix(tenantID, outletID))
	if !found || rest == "" {
		return false
	}
	return !strings.ContainsAny(rest, "/\\") && !strings.Contains(rest, "..")
}

// LogoKeyPrefix is the tenant-scoped namespace every merchant logo key lives
// under. It is not outlet-scoped because a logo belongs to the business.
func LogoKeyPrefix(tenantID string) string {
	return "tenants/" + tenantID + "/logo/"
}

// LogoKey builds a merchant logo object key inside the tenant namespace.
func LogoKey(tenantID, name string) string {
	return LogoKeyPrefix(tenantID) + name
}

// IsLogoKey reports whether key is a logo object owned by the given tenant.
func IsLogoKey(tenantID, key string) bool {
	rest, found := strings.CutPrefix(key, LogoKeyPrefix(tenantID))
	if !found || rest == "" {
		return false
	}
	return !strings.ContainsAny(rest, "/\\") && !strings.Contains(rest, "..")
}

// PlatformLogoKeyPrefix is the platform-scoped namespace every platform branding
// logo key lives under. It carries no tenant because the logo belongs to the
// platform itself rather than to a merchant.
func PlatformLogoKeyPrefix() string {
	return "platform/logo/"
}

// PlatformLogoKey builds a platform branding logo object key.
func PlatformLogoKey(name string) string {
	return PlatformLogoKeyPrefix() + name
}

// IsPlatformLogoKey reports whether key is a platform branding logo object.
func IsPlatformLogoKey(key string) bool {
	rest, found := strings.CutPrefix(key, PlatformLogoKeyPrefix())
	if !found || rest == "" {
		return false
	}
	return !strings.ContainsAny(rest, "/\\") && !strings.Contains(rest, "..")
}

// AvatarKeyPrefix is the user-scoped namespace every avatar key lives under. It
// carries only the user id because an avatar belongs to a person, not to a
// tenant.
func AvatarKeyPrefix(userID string) string {
	return "users/" + userID + "/avatar/"
}

// AvatarKey builds a user avatar object key inside the user namespace.
func AvatarKey(userID, name string) string {
	return AvatarKeyPrefix(userID) + name
}

// IsAvatarKey reports whether key is an avatar object owned by the given user.
// It rejects foreign and path-traversing keys so a user can never attach an
// object they do not own.
func IsAvatarKey(userID, key string) bool {
	rest, found := strings.CutPrefix(key, AvatarKeyPrefix(userID))
	if !found || rest == "" {
		return false
	}
	return !strings.ContainsAny(rest, "/\\") && !strings.Contains(rest, "..")
}

// newObjectID returns a random RFC 4122 version 4 UUID string.
func newObjectID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("uploads: generate object id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
