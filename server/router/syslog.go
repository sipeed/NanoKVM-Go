package router

import (
	"github.com/gin-gonic/gin"

	"NanoKVM-Server/middleware"
	"NanoKVM-Server/service/syslog"
)

func syslogRouter(r *gin.Engine) {
	service := syslog.Default()

	api := r.Group("/api").Use(middleware.CheckToken())

	api.GET("/vm/syslog", service.GetSettings)  // get log forwarding settings and counters
	api.POST("/vm/syslog", service.SetSettings) // set log forwarding
}
