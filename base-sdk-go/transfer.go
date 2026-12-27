package basesdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Upload streams body to a signed upload URL without API authentication.
func (c *Client) Upload(ctx context.Context, uploadURL string, body io.Reader, size int64, headers map[string]string) error {
	u, err := url.Parse(uploadURL)
	if err != nil || uploadURL == "" || !u.IsAbs() || !validURL(u) {
		return errors.New("invalid upload URL")
	}
	if body == nil {
		return errors.New("upload body is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), body)
	if err != nil {
		return errors.New("construct upload request")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if size >= 0 {
		req.ContentLength = size
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return fmt.Errorf("upload request failed: %w", urlErr.Err)
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return httpError(res, c.metadata(res))
	}
	_, err = io.Copy(io.Discard, res.Body)
	return err
}

// Download writes a temporary download URL to dst without API authentication.
func (c *Client) Download(ctx context.Context, downloadURL string, dst io.Writer) error {
	u, err := url.Parse(downloadURL)
	if err != nil || downloadURL == "" {
		return errors.New("invalid download URL")
	}
	u = c.endpoint.ResolveReference(u)
	if !validURL(u) {
		return errors.New("invalid download URL")
	}
	if dst == nil {
		return errors.New("download destination is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return errors.New("construct download request")
	}
	res, err := c.download.Do(req)
	if err != nil {
		// HTTP transport errors contain the entire URL, including signed queries.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return fmt.Errorf("download request failed: %w", urlErr.Err)
		}
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return httpError(res, c.metadata(res))
	}
	_, err = io.Copy(dst, res.Body)
	return err
}
