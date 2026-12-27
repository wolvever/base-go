package main

import (
	"log"

	"github.com/wolvever/base-go/host"
	"github.com/wolvever/base-go/middleware"
)

func main() {
	router := host.NewGinEngine()
	router.GET("/ping", middleware.Ping())
	log.Fatal(host.NewHTTPServer("127.0.0.1:8080", router).ListenAndServe())
}
