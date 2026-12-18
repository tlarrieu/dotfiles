package github

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/cli/go-gh/v2/pkg/api"
)

// Gitattributes: repo's .gitattributes, on its default branch, as is
// (none there: "")
func (c *Client) Gitattributes(ctx context.Context, repo string) (string, error) {
	var file struct{ Content, Encoding string }
	err := c.REST(ctx, http.MethodGet, "repos/"+repo+"/contents/.gitattributes", nil, &file)
	var h *api.HTTPError
	if errors.As(err, &h) && h.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if file.Encoding != "base64" {
		return file.Content, nil
	}
	data, err := base64.StdEncoding.DecodeString(stripNewlines(file.Content)) // (GitHub's: broken in lines)
	return string(data), err
}

func stripNewlines(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\n' && s[i] != '\r' {
			out = append(out, s[i])
		}
	}
	return string(out)
}
