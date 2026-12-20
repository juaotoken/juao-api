package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"

	"github.com/gin-gonic/gin"
)

func SetVideoRouter(router *gin.Engine) {
	videoSharedRouter := router.Group("/v1")
	videoSharedRouter.Use(middleware.RouteTag("relay"))
	videoSharedRouter.Use(middleware.TokenAuth())
	videoSharedRouter.Use(middleware.SystemPerformanceCheck())
	videoSharedRouter.POST(
		"/video/generations",
		middleware.VolcAssetChannelPin(),
		middleware.PinTaskPluginEndpoint(),
		middleware.TaskPluginEndpointOnly(middleware.ModelRequestRateLimit()),
		middleware.PrepareTaskPluginEndpoint(),
		middleware.Distribute(),
		func(c *gin.Context) {
			controller.RelayTaskPluginEndpoint(c, controller.RelayTask)
		},
	)

	// The task list selects no channel, so it skips Distribute (whose token
	// model-limit check would reject the model-less request).
	videoListRouter := router.Group("/v1")
	videoListRouter.Use(middleware.RouteTag("relay"), middleware.TokenAuth())
	videoListRouter.GET("/video/generations", controller.RelayVolcVideoList)

	videoV1Router := router.Group("/v1")
	videoV1Router.Use(middleware.RouteTag("relay"))
	videoV1Router.Use(middleware.TokenAuth(), middleware.Distribute())
	{
		videoV1Router.GET("/video/generations/:task_id", controller.RelayTaskFetch)
		videoV1Router.POST("/videos/:video_id/remix", controller.RelayTask)
	}
}

func SetVolcAssetRouter(router *gin.Engine) {
	assetRouter := router.Group("/v1/volcengine/assets")
	assetRouter.Use(middleware.RouteTag("relay"), middleware.TokenAuth(), middleware.SystemPerformanceCheck())
	{
		assetRouter.POST("", controller.VolcAssetCreate)
		assetRouter.GET("", controller.VolcAssetList)
		assetRouter.POST("/auth-sessions", controller.VolcAssetAuthSession)
		assetRouter.POST("/groups/by-byted-token", controller.VolcAssetGroupByBytedToken)
		assetRouter.GET("/:logical_id", controller.VolcAssetDetail)
		assetRouter.DELETE("/:logical_id", controller.VolcAssetDelete)
	}
}

// SetArkVideoRouter serves the Volcengine Ark video task API for Volcengine
// Video channels (500), with Ark's request, response and error shapes: POST to
// submit, GET /:task_id, GET to list. DELETE is answered with Ark's
// "not supported yet" error. Like the DashScope routes they live on the
// engine, outside the /api management group, with relay middleware only.
func SetArkVideoRouter(router *gin.Engine) {
	arkRouter := router.Group("/api/v3/contents/generations/tasks")
	arkRouter.Use(middleware.RouteTag("relay"), controller.ArkErrorFormat(), middleware.TokenAuth())
	arkRouter.POST(
		"",
		middleware.SystemPerformanceCheck(),
		middleware.VolcAssetChannelPin(),
		middleware.ModelRequestRateLimit(),
		func(c *gin.Context) {
			c.Set("relay_mode", relayconstant.RelayModeVideoSubmit)
			c.Next()
		},
		middleware.Distribute(),
		controller.RelayArkVideoSubmit,
	)
	arkRouter.GET("", controller.RelayArkVideoList)
	arkRouter.GET("/:task_id", controller.RelayArkVideoTask)
	arkRouter.DELETE("/:task_id", controller.RelayArkVideoDelete)
}

// SetDashScopeVideoRouter serves the Alibaba Cloud Bailian (DashScope) native
// video-synthesis API for DashScope Video channels (501). The routes live on
// the engine, outside the /api management group, so they carry relay
// middleware only.
func SetDashScopeVideoRouter(router *gin.Engine) {
	submitRouter := router.Group("/api/v1/services/aigc/video-generation")
	submitRouter.Use(middleware.RouteTag("relay"), controller.DashScopeErrorFormat(), middleware.TokenAuth(), middleware.SystemPerformanceCheck())
	submitRouter.POST(
		"/video-synthesis",
		middleware.ModelRequestRateLimit(),
		func(c *gin.Context) {
			c.Set("relay_mode", relayconstant.RelayModeVideoSubmit)
			c.Next()
		},
		middleware.Distribute(),
		controller.RelayDashScopeVideoSubmit,
	)

	taskRouter := router.Group("/api/v1/tasks")
	taskRouter.Use(middleware.RouteTag("relay"), controller.DashScopeErrorFormat(), middleware.TokenAuth())
	taskRouter.GET("/:task_id", controller.RelayDashScopeVideoTask)
}
