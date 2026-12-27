package basesdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const errorBodyLimit = 64 << 10

// Response holds metadata from the final HTTP response.
type Response struct {
	StatusCode int
	Header     http.Header
	RequestID  string
	ETag       string
}

// APIError describes an HTTP failure returned by the service.
type APIError struct {
	StatusCode int             `json:"statusCode"`
	Code       string          `json:"code,omitempty"`
	Message    string          `json:"message"`
	RequestID  string          `json:"requestId,omitempty"`
	Details    json.RawMessage `json:"details,omitempty"`
}

// Error includes the status, service code and request ID when available.
func (e *APIError) Error() string {
	summary := fmt.Sprintf("HTTP %d", e.StatusCode)
	if e.Code != "" {
		summary += " " + e.Code
	}
	if e.RequestID != "" {
		summary += " (request " + e.RequestID + ")"
	}
	return summary + ": " + e.Message
}

func (c *Client) metadata(res *http.Response) Response {
	if res == nil {
		return Response{}
	}
	return Response{
		StatusCode: res.StatusCode,
		Header:     res.Header.Clone(),
		RequestID:  res.Header.Get(c.requestIDHeader),
		ETag:       res.Header.Get("ETag"),
	}
}

func httpError(res *http.Response, meta Response) error {
	body, err := io.ReadAll(io.LimitReader(res.Body, errorBodyLimit+1))
	failure := &APIError{}
	if err == nil && len(body) <= errorBodyLimit {
		// Unknown JSON error formats still return status and request ID.
		_ = json.Unmarshal(body, failure)
	}
	failure.StatusCode = meta.StatusCode
	if meta.RequestID != "" {
		failure.RequestID = meta.RequestID
	}
	if failure.Message == "" {
		failure.Message = http.StatusText(meta.StatusCode)
	}
	if failure.Message == "" {
		failure.Message = "request failed"
	}
	return failure
}

func decodeResponse(res *http.Response, out any, limit int64) error {
	if res.StatusCode == http.StatusNoContent {
		return nil
	}
	var body io.Reader = res.Body
	if limit > 0 {
		body = io.LimitReader(body, limit+1)
		if res.ContentLength > limit && res.Request != nil && res.Request.Method != http.MethodHead {
			return ErrBodyLimit
		}
	}
	if out == nil {
		n, err := io.Copy(io.Discard, body)
		if limit > 0 && n > limit {
			return ErrBodyLimit
		}
		return err
	}
	if limit > 0 {
		// Check the size before mutating the caller's result.
		b, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		if int64(len(b)) > limit {
			return ErrBodyLimit
		}
		if err = json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("decode HTTP %d response: %w", res.StatusCode, err)
		}
		return nil
	}
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("decode HTTP %d response: %w", res.StatusCode, err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		if err == nil {
			err = errors.New("multiple JSON values")
		}
		return fmt.Errorf("decode HTTP %d response: %w", res.StatusCode, err)
	}
	return nil
}
