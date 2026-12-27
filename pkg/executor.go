package core

import (
	"net/http"

	"github.com/wolvever/base-go/constants"
	"github.com/wolvever/base-go/errors"
)

type Executor func(ctx *Context, req interface{}, resp interface{}) *errors.Error

func Execute(context *Context, req interface{}, resp interface{}, exec Executor) {
	requestID := context.GetHeader(constants.HeaderRequestID)

	err := context.ShouldBind(&req)
	if err != nil {
		context.AbortWithStatusJSON(http.StatusBadRequest, &errors.Error{
			Code:      "MalformedJSON",
			Message:   err.Error(),
			RequestID: requestID,
		})
		return
	}

	errDetail := exec(context, req, resp)
	if errDetail != nil {
		errDetail.RequestID = requestID
		context.AbortWithStatusJSON(http.StatusInternalServerError, errDetail)
		return
	}

	context.JSON(http.StatusOK, resp)
}
