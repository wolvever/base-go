package errors

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"github.com/pkg/errors"
	"go.mongodb.org/mongo-driver/mongo"
	"gorm.io/gorm"

	"github.com/wolvever/base-go/constants"
)

var (
	ErrorNotImplemented              = NewError(http.StatusInternalServerError, "NotImplemented", "This operation is not implemented.")
	ErrorAccessDenied                = NewError(http.StatusForbidden, "AccessDenied", "Access denied.")
	ErrorInappropriateJSON           = NewError(http.StatusBadRequest, "InappropriateJSON", "The JSON you provided was well-formed and valid, but not appropriate for this operation.")
	ErrorInternalError               = NewError(http.StatusInternalServerError, "InternalError", "We encountered an internal error. Please try again.")
	ErrorInvalidHTTPRequest          = NewError(http.StatusBadRequest, "InvalidHTTPRequest", "There was an error in the body of your HTTP request.")
	ErrorInvalidURI                  = NewError(http.StatusBadRequest, "InvalidURI", "Could not parse the specified URI.")
	ErrorMalformedJSON               = NewError(http.StatusBadRequest, "MalformedJSON", "The JSON you provided was not well-formed.")
	ErrorInvalidVersion              = NewError(http.StatusNotFound, "InvalidVersion", "The API version specified was invalid.")
	ErrorRequestExpired              = NewError(http.StatusBadRequest, "RequestExpired", "Request has expired.")
	ErrorIdempotentParameterMismatch = NewError(http.StatusForbidden, "IdempotentParameterMismatch", "The request uses the same client token as a previous, but non-identical request.")
	ErrorResourceNotFound            = NewError(http.StatusNotFound, "ResourceNotFound", "The resource was not found.")
	ErrorResourceIsExists            = NewError(http.StatusConflict, "ResourceIsExists", "The resource already exists.")
	ErrorAPINotFound                 = NewError(http.StatusNotFound, "APINotFound", "The API was not found.")
)

var dbOrderErrMsgRegex = regexp.MustCompile("^Unknown column '(?P<column>.+?)' in 'order clause'$")

var _ error = (*Error)(nil)

// Error 公共错误结构
type Error struct {
	// Code 错误码
	Code string `json:"code"`

	// Message 详细错误信息
	Message string `json:"message"`

	// RequestID 请求id，接收到请求的时候由中间件自动注入
	RequestID string `json:"requestId"`

	// Status http 状态码，在response body中不会返回
	Status int `json:"-"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("error code: %s, message: %s, requestID: %s", e.Code, e.Message, e.RequestID)
}

func NewError(status int, code string, message string) error {
	return &Error{
		Status:  status,
		Code:    code,
		Message: message,
	}
}

func NewEmptyParameter(parameterName string) error {
	return &Error{
		Status:  http.StatusBadRequest,
		Code:    "InvalidParameter",
		Message: "Parameter " + parameterName + " is empty",
	}
}

func NewInvalidParameter(message string) error {
	return &Error{
		Status:  http.StatusBadRequest,
		Code:    "InvalidParameter",
		Message: message,
	}
}

func NewDBError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrorResourceNotFound
	}

	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return ErrorResourceIsExists
	}

	if strings.HasPrefix(err.Error(), "UNIQUE constraint failed") {
		return ErrorResourceIsExists
	}

	// unknown column in order clause
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1054 {
		m := dbOrderErrMsgRegex.FindStringSubmatch(mysqlErr.Message)
		if len(m) > dbOrderErrMsgRegex.NumSubexp() {
			return NewInvalidParameter("Unknown field used in orderBy")
		}
	}

	// mongodb error
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ErrorResourceNotFound
	}
	if mongo.IsDuplicateKeyError(err) {
		return ErrorResourceIsExists
	}

	return NewError(http.StatusInternalServerError, "InternalError", err.Error())
}

func New(err error) *Error {
	if err == nil {
		return nil
	}

	switch e := err.(type) {
	case *Error:
		return &Error{
			Status:    e.Status,
			Code:      e.Code,
			Message:   e.Message,
			RequestID: e.RequestID,
		}
	default:
		return &Error{
			Status:  http.StatusInternalServerError,
			Code:    "InternalError",
			Message: err.Error(),
		}
	}
}

// IsStatusCode check error's http status code equal to targetCode
func IsStatusCode(err error, targetCode int) bool {
	switch e := err.(type) {
	case *Error:
		return e.Status == targetCode
	}
	return false
}

// Wrap returns a new error with wrap message
func Wrap(err error, message string) error {
	switch e := err.(type) {
	case *Error:
		newError := &Error{
			Code:      e.Code,
			Message:   message + " " + e.Message,
			RequestID: e.RequestID,
			Status:    e.Status,
		}
		return newError
	}
	return errors.Wrap(err, message)
}

func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		lastErr := c.Errors.Last()
		if lastErr == nil {
			return
		}

		AbortWithError(c, lastErr.Err)
	}
}

func AbortWithError(c *gin.Context, err error) {
	wrong := New(err)
	wrong.RequestID = c.GetHeader(constants.HeaderRequestID)
	c.AbortWithStatusJSON(wrong.Status, wrong)
}
