package main

import (
	"cmp"
	"database/sql"
	"log"
	"net/http"
	"os"

	"github.com/getsentry/sentry-go"
	sentrygin "github.com/getsentry/sentry-go/gin"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/knokkelmanns/go-from-scratch-project-278/internal/db"
)

func setupRouter(queries *db.Queries, baseURL string) *gin.Engine {
	router := gin.Default() // includes Logger and Recovery middleware
	// Repanic lets gin.Recovery respond with 500 after the panic is reported
	router.Use(sentrygin.New(sentrygin.Options{Repanic: true}))

	router.Use(cors.New(cors.Config{
		AllowOrigins:  []string{"http://localhost:5173"},
		AllowMethods:  []string{"GET", "POST", "PUT", "DELETE"},
		AllowHeaders:  []string{"Content-Type", "Range"},
		ExposeHeaders: []string{"Content-Range"}, // the frontend reads the total from it
	}))

	router.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})

	links := linkHandler{queries: queries, baseURL: baseURL}
	links.register(router)

	router.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	})

	return router
}

func main() {
	// An empty DSN disables sending, so local runs need no Sentry project
	if err := sentry.Init(sentry.ClientOptions{Dsn: os.Getenv("SENTRY_DSN")}); err != nil {
		log.Printf("sentry init: %v", err)
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	conn, err := sql.Open("pgx", databaseURL)
	if err != nil {
		log.Fatal(err)
	}

	baseURL := cmp.Or(os.Getenv("BASE_URL"), "http://localhost:8080")
	if err := setupRouter(db.New(conn), baseURL).Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
