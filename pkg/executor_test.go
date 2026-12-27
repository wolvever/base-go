package core

import (
	"context"
	"github.com/gin-gonic/gin"
	"testing"
)

type TestRequest struct {
	Field1  string `path:":field1"`
	Field2  string `path:"field2"`
	Field3  string `path:"field3"`
	Field4  string `path:"field4"`
	Field5  string `path:"field5"`
	Field6  string `path:"field6"`
	Field7  string `path:"field7"`
	Field8  string `path:"field8"`
	Field9  string `path:"field9"`
	Field10 string `path:"field10"`
}

func BenchmarkScan(b *testing.B) {
	b.Run("context", func(b *testing.B) {
		for n := 0; n < b.N; n++ {
			ctx := context.Background()
			for k, v := range getParams() {
				newCtx := context.WithValue(ctx, k, v)
				ctx = newCtx
			}
		}
	})
}

func getParams() []gin.Param {
	param1 := gin.Param{
		Key:   ":field1",
		Value: "value1",
	}
	param2 := gin.Param{
		Key:   "field2",
		Value: "value2",
	}
	param3 := gin.Param{
		Key:   "field3",
		Value: "value3",
	}
	param4 := gin.Param{
		Key:   "field4",
		Value: "value4",
	}
	param5 := gin.Param{
		Key:   "field5",
		Value: "value5",
	}
	param6 := gin.Param{
		Key:   "field6",
		Value: "value6",
	}
	param7 := gin.Param{
		Key:   "field7",
		Value: "value7",
	}
	param8 := gin.Param{
		Key:   "field8",
		Value: "value8",
	}
	param9 := gin.Param{
		Key:   "field9",
		Value: "value9",
	}
	param10 := gin.Param{
		Key:   "field10",
		Value: "value10",
	}
	params := []gin.Param{
		param1, param2, param3, param4, param5,
		param6, param7, param8, param9, param10}
	return params
}
