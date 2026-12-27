// Package server provides Gin response helpers.
package server

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/wolvever/base-go/constants"
	"github.com/wolvever/base-go/errors"
)

func Abort(c *gin.Context, err error) {
	if errDetail, ok := err.(*errors.Error); ok {
		c.Status(errDetail.Status)
		c.Abort()
		_ = c.Error(errDetail)
		return
	}

	c.Status(http.StatusInternalServerError)
	c.Abort()
	_ = c.Error(err)
}

func OK(c *gin.Context, resp interface{}) {
	if resp == nil {
		c.Data(http.StatusOK, constants.ContentTypeJSON, nil)
		return
	}
	c.JSON(http.StatusOK, resp)
}
