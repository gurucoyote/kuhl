package brurun

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"

	"github.com/gurucoyote/kuhl/internal/bru"
)

// multipartValue marks a file inside a form: "file: @./avatar.png". The path is
// relative to the .bru file, which is what a person writing the collection sees.
const multipartFilePrefix = "@"

// buildMultipart turns a body:multipartForm block into a body and its content
// type. Text fields are sent as they are; a value starting with @ is a file next
// to the .bru file. A missing file is an error naming the path, never an empty
// part that would look like a successful upload.
func buildMultipart(where string, col *bru.Collection, r bru.Request, block bru.Block) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	for _, e := range block.Entries {
		value, err := col.Interpolate(where, r, e.Value)
		if err != nil {
			return nil, "", err
		}
		if strings.HasPrefix(value, multipartFilePrefix) {
			rel := strings.TrimSpace(strings.TrimPrefix(value, multipartFilePrefix))
			clean := filepath.Clean(rel)
			if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
				return nil, "", fmt.Errorf("%s:%d: %s: file path must stay inside the collection, got %q", where, e.Line, e.Key, rel)
			}
			path := filepath.Join(col.Root, filepath.Dir(r.Path), clean)
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, "", fmt.Errorf("%s:%d: %s: reading the file: %w", where, e.Line, e.Key, err)
			}
			part, err := w.CreateFormFile(e.Key, filepath.Base(path))
			if err != nil {
				return nil, "", err
			}
			if _, err := part.Write(data); err != nil {
				return nil, "", err
			}
			continue
		}
		if err := w.WriteField(e.Key, value); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

// multipartFields is the shape a script builds with require("form-data"): a list
// of name/value pairs, where a value may be a file path. The host turns it into
// the body, so a script does not need streams.
type multipartFields struct {
	fields []multipartField
}

type multipartField struct {
	name  string
	value string
	file  bool
}

// buildScriptMultipart is the same body from a script-built form.
func buildScriptMultipart(where string, col *bru.Collection, r bru.Request, form *multipartFields) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range form.fields {
		if !f.file {
			if err := w.WriteField(f.name, f.value); err != nil {
				return nil, "", err
			}
			continue
		}
		clean := filepath.Clean(f.value)
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return nil, "", fmt.Errorf("%s: %s: file path must stay inside the collection, got %q", where, f.name, f.value)
		}
		path := filepath.Join(col.Root, filepath.Dir(r.Path), clean)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, "", fmt.Errorf("%s: %s: reading the file: %w", where, f.name, err)
		}
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, f.name, filepath.Base(path)))
		h.Set("Content-Type", "application/octet-stream")
		part, err := w.CreatePart(h)
		if err != nil {
			return nil, "", err
		}
		if _, err := part.Write(data); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}
