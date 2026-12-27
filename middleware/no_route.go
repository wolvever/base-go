package middleware

import (
	"github.com/gin-gonic/gin"

	"github.com/wolvever/base-go/errors"
)

func APINotFound() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Abort()
		_ = c.Error(errors.ErrorAPINotFound)
	}
}
