package app

import (
	"strings"

	"github.com/dotcommander/zai/internal/app/fileutil"
)

// AttachmentPaths returns the ordered attachments, accepting the legacy scalar
// field when no list was supplied. Values are literal paths and URLs.
func (opts ChatOptions) AttachmentPaths() []string {
	if opts.FilePaths != nil {
		return opts.FilePaths
	}
	if opts.FilePath != "" {
		return []string{opts.FilePath}
	}
	return nil
}

// EnableSessionFileReuse scopes local file reuse to this client and its selected
// attachments. Call before starting chat requests.
func (c *Client) EnableSessionFileReuse(paths ...string) {
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if path != "" && !seen[path] && !strings.HasPrefix(path, "https://") && !strings.HasPrefix(path, "http://") {
			c.fileReader = fileutil.NewSessionFileReader(c.fileReader, path)
			seen[path] = true
		}
	}
}
