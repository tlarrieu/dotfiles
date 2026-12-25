package github

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/cli/go-gh/v2/pkg/api"
)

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
	data, err := base64.StdEncoding.DecodeString(file.Content) // broken in lines: ignored
	return string(data), err
}
