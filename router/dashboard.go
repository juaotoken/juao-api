package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

func SetDashboardRouter(router *gin.Engine) {
	apiRouter := router.Group("/")
	apiRouter.Use(middleware.RouteTag("old_api"))
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression))
	apiRouter.Use(middleware.GlobalAPIRateLimit())
	apiRouter.Use(middleware.CORS())
	apiRouter.Use(middleware.TokenAuth())
	{
		apiRouter.GET("/dashboard/billing/subscription", controller.GetSubscription)
		apiRouter.GET("/v1/dashboard/billing/subscription", controller.GetSubscription)
		apiRouter.GET("/dashboard/billing/usage", controller.GetUsage)
		apiRouter.GET("/v1/dashboard/billing/usage", controller.GetUsage)
	}
}

// SetUsageAPIRouter registers the customer usage API: sk- token access to the
// caller's own balance, usage report, log rows and log exports.
func SetUsageAPIRouter(router *gin.Engine) {
	usageRouter := router.Group("/v1/usage")
	usageRouter.Use(middleware.RouteTag("old_api"))
	usageRouter.Use(middleware.CORS())
	usageRouter.Use(middleware.DisableCache())
	usageRouter.Use(middleware.UsageAPIAuth())
	{
		usageRouter.GET("/balance", middleware.UsageQueryRateLimit(), controller.GetUsageBalance)
		usageRouter.GET("/report", middleware.UsageQueryRateLimit(), controller.GetUsageReport)
		usageRouter.GET("/logs", middleware.UsageQueryRateLimit(), controller.GetUsageLogs)
		usageRouter.POST("/export", middleware.UsageExportRateLimit(), controller.CreateUsageExport)
		usageRouter.GET("/export/:task_id", controller.GetUsageExport)
		usageRouter.GET("/export/:task_id/download", controller.DownloadUsageExport)
	}
}
