package googledrive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/googleauth"
)

const (
	folderMimeType = "application/vnd.google-apps.folder"
	fileFields     = "id,name,mimeType,size"
)

var ErrNotFound = errors.New("google drive file not found")

// File is the metadata returned after an upload or before a download.
type File struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
}

// Drive wraps the Google Drive v3 service with a service account. Every path is relative to the base folder.
// A nil *Drive means Google Drive is not configured.
type Drive struct {
	service    *drive.Service
	baseName   string
	mu         sync.Mutex
	baseFolder string
}

// New builds the Drive client from the service account key file. It returns nil when Google Drive is not configured.
func New(ctx context.Context, cfg config.Config) (*Drive, error) {
	clientOption, err := googleauth.ClientOption(cfg, googleauth.DriveScope)
	if err != nil {
		return nil, err
	}
	if clientOption == nil {
		return nil, nil
	}
	baseName := strings.Trim(strings.TrimSpace(cfg.GoogleDriveBaseFolder), "/")
	if baseName == "" {
		return nil, errors.New("AAPTHA_GOOGLE_DRIVE_BASE_FOLDER is required when Google Drive is configured")
	}
	service, err := drive.NewService(ctx, clientOption)
	if err != nil {
		return nil, fmt.Errorf("create Google Drive service: %w", err)
	}
	return &Drive{service: service, baseName: baseName}, nil
}

// Upload stores content as filename inside folderPath under the base folder, creating missing folders. An existing file with the same name is replaced.
func (d *Drive) Upload(ctx context.Context, folderPath, filename, contentType string, body io.Reader) (File, error) {
	folderID, err := d.ensureFolderPath(ctx, folderPath)
	if err != nil {
		return File{}, err
	}
	existing, err := d.findFile(ctx, folderID, filename)
	if err != nil {
		return File{}, err
	}
	var result *drive.File
	if existing != nil {
		result, err = d.service.Files.Update(existing.Id, &drive.File{}).
			Media(body, googleapi.ContentType(contentType)).Fields(fileFields).
			SupportsAllDrives(true).Context(ctx).Do()
	} else {
		result, err = d.service.Files.Create(&drive.File{Name: filename, Parents: []string{folderID}}).
			Media(body, googleapi.ContentType(contentType)).Fields(fileFields).
			SupportsAllDrives(true).Context(ctx).Do()
	}
	if err != nil {
		return File{}, fmt.Errorf("upload file to Google Drive: %w", err)
	}
	return toFile(result), nil
}

// Download returns the content of the file at objectPath (folders plus file name, relative to the base folder). The caller must close the reader.
func (d *Drive) Download(ctx context.Context, objectPath string) (io.ReadCloser, File, error) {
	folderPath, filename := path.Split(objectPath)
	folderID, err := d.findFolderPath(ctx, folderPath)
	if err != nil {
		return nil, File{}, err
	}
	existing, err := d.findFile(ctx, folderID, filename)
	if err != nil {
		return nil, File{}, err
	}
	if existing == nil {
		return nil, File{}, ErrNotFound
	}
	response, err := d.service.Files.Get(existing.Id).SupportsAllDrives(true).Context(ctx).Download()
	if err != nil {
		return nil, File{}, fmt.Errorf("download file from Google Drive: %w", err)
	}
	return response.Body, toFile(existing), nil
}

// baseFolderID finds the base folder by name among folders the service account can see. The result is cached after success.
func (d *Drive) baseFolderID(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.baseFolder != "" {
		return d.baseFolder, nil
	}
	query := fmt.Sprintf("mimeType = '%s' and name = '%s' and trashed = false", folderMimeType, escapeQuery(d.baseName))
	result, err := d.service.Files.List().Q(query).Fields("files(id,name)").PageSize(2).
		SupportsAllDrives(true).IncludeItemsFromAllDrives(true).Context(ctx).Do()
	if err != nil {
		return "", fmt.Errorf("search Google Drive base folder: %w", err)
	}
	switch len(result.Files) {
	case 0:
		return "", fmt.Errorf("google drive base folder %q was not found; share it with the service account", d.baseName)
	case 1:
		d.baseFolder = result.Files[0].Id
		return d.baseFolder, nil
	default:
		return "", fmt.Errorf("multiple folders named %q are visible to the service account; keep one", d.baseName)
	}
}

func (d *Drive) ensureFolderPath(ctx context.Context, folderPath string) (string, error) {
	parentID, err := d.baseFolderID(ctx)
	if err != nil {
		return "", err
	}
	for _, name := range splitFolders(folderPath) {
		folderID, found, err := d.findFolder(ctx, parentID, name)
		if err != nil {
			return "", err
		}
		if !found {
			created, err := d.service.Files.Create(&drive.File{
				Name: name, MimeType: folderMimeType, Parents: []string{parentID},
			}).Fields("id").SupportsAllDrives(true).Context(ctx).Do()
			if err != nil {
				return "", fmt.Errorf("create Google Drive folder: %w", err)
			}
			folderID = created.Id
		}
		parentID = folderID
	}
	return parentID, nil
}

func (d *Drive) findFolderPath(ctx context.Context, folderPath string) (string, error) {
	parentID, err := d.baseFolderID(ctx)
	if err != nil {
		return "", err
	}
	for _, name := range splitFolders(folderPath) {
		folderID, found, err := d.findFolder(ctx, parentID, name)
		if err != nil {
			return "", err
		}
		if !found {
			return "", ErrNotFound
		}
		parentID = folderID
	}
	return parentID, nil
}

func (d *Drive) findFolder(ctx context.Context, parentID, name string) (string, bool, error) {
	query := fmt.Sprintf("mimeType = '%s' and name = '%s' and '%s' in parents and trashed = false",
		folderMimeType, escapeQuery(name), parentID)
	result, err := d.service.Files.List().Q(query).Fields("files(id,name)").PageSize(1).
		SupportsAllDrives(true).IncludeItemsFromAllDrives(true).Context(ctx).Do()
	if err != nil {
		return "", false, fmt.Errorf("search Google Drive folder: %w", err)
	}
	if len(result.Files) == 0 {
		return "", false, nil
	}
	return result.Files[0].Id, true, nil
}

func (d *Drive) findFile(ctx context.Context, parentID, name string) (*drive.File, error) {
	query := fmt.Sprintf("name = '%s' and '%s' in parents and mimeType != '%s' and trashed = false",
		escapeQuery(name), parentID, folderMimeType)
	result, err := d.service.Files.List().Q(query).Fields("files(id,name,mimeType,size)").PageSize(1).
		SupportsAllDrives(true).IncludeItemsFromAllDrives(true).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("search Google Drive file: %w", err)
	}
	if len(result.Files) == 0 {
		return nil, nil
	}
	return result.Files[0], nil
}

func splitFolders(folderPath string) []string {
	trimmed := strings.Trim(folderPath, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func escapeQuery(value string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value)
}

func toFile(file *drive.File) File {
	return File{ID: file.Id, Name: file.Name, MimeType: file.MimeType, Size: file.Size}
}
