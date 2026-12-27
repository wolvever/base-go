package basesdk

import (
	"context"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"sort"
	"strings"
	"sync"
)

// Upload represents a single streamed multipart file.
type Upload struct {
	Filename string
	// Reader is a single-use stream and remains open after the request.
	Reader io.Reader
	// Open replaces Reader for retryable uploads. Each call must return the
	// same file contents. The client closes each stream.
	Open func(context.Context) (io.ReadCloser, error)
}

// MultipartBody returns a streamed multipart request. Close body after sending
// the request or abandoning it. MultipartBody leaves file.Reader open.
func MultipartBody(fields map[string]string, file Upload) (body io.ReadCloser, contentType string, err error) {
	if file.Reader == nil || file.Open != nil || !validFilename(file.Filename) {
		return nil, "", fmt.Errorf("valid upload filename and reader are required")
	}
	boundary, contentType := multipartBoundary()
	return streamMultipart(boundary, fields, file.Filename, file.Reader, nil), contentType, nil
}

// MultipartBodyFactory returns a multipart stream factory with a fixed
// boundary and fields. Supply its content type with each request.
func MultipartBodyFactory(fields map[string]string, file Upload) (BodyFactory, string, error) {
	if file.Open == nil || file.Reader != nil || !validFilename(file.Filename) {
		return nil, "", fmt.Errorf("valid upload filename and file opener are required")
	}
	boundary, contentType := multipartBoundary()
	fields = maps.Clone(fields)
	return func(ctx context.Context) (io.ReadCloser, error) {
		source, err := file.Open(ctx)
		if err != nil {
			if source != nil {
				source.Close()
			}
			return nil, err
		}
		if source == nil {
			return nil, fmt.Errorf("file opener returned a nil reader")
		}
		return streamMultipart(boundary, fields, file.Filename, source, sync.OnceValue(source.Close)), nil
	}, contentType, nil
}

func validFilename(name string) bool {
	return name != "" && !strings.ContainsAny(name, "\x00\r\n/\\")
}

func multipartBoundary() (boundary, contentType string) {
	writer := multipart.NewWriter(io.Discard)
	return writer.Boundary(), writer.FormDataContentType()
}

type multipartStream struct {
	*io.PipeReader
	closeFile func() error
}

func (body multipartStream) Close() error {
	_ = body.PipeReader.Close()
	if body.closeFile != nil {
		return body.closeFile()
	}
	return nil
}

func streamMultipart(boundary string, fields map[string]string, filename string, source io.Reader, closeFile func() error) io.ReadCloser {
	reader, writer := io.Pipe()
	multipartWriter := multipart.NewWriter(writer)
	_ = multipartWriter.SetBoundary(boundary) // The boundary came from multipart.NewWriter.
	go func() {
		err := writeMultipart(multipartWriter, fields, filename, source)
		if closeFile != nil {
			_ = closeFile()
		}
		_ = writer.CloseWithError(err)
	}()
	return multipartStream{PipeReader: reader, closeFile: closeFile}
}

func writeMultipart(writer *multipart.Writer, fields map[string]string, filename string, source io.Reader) error {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writer.WriteField(name, fields[name]); err != nil {
			return err
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return err
	}
	if _, err = io.Copy(part, source); err != nil {
		return err
	}
	return writer.Close()
}
