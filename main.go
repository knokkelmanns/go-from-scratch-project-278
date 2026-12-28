package main

import (
	"log"
	"net/http"
	"os"

	"github.com/getsentry/sentry-go"
	sentrygin "github.com/getsentry/sentry-go/gin"
	"github.com/gin-gonic/gin"
)

func setupRouter() *gin.Engine {
	router := gin.Default() // includes Logger and Recovery middleware
	// Repanic lets gin.Recovery respond with 500 after the panic is reported
	router.Use(sentrygin.New(sentrygin.Options{Repanic: true}))

	router.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})

	return router
}

func main() {
	// An empty DSN disables sending, so local runs need no Sentry project
	if err := sentry.Init(sentry.ClientOptions{Dsn: os.Getenv("SENTRY_DSN")}); err != nil {
		log.Printf("sentry init: %v", err)
	}

	if err := setupRouter().Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
