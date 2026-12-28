package main

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

func setupRouter() *gin.Engine {
	router := gin.Default() // includes Logger and Recovery middleware

	router.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})

	return router
}

func main() {
	if err := setupRouter().Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
