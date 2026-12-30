package api

import (
	"context"
	"net/http"
	"sync"

	"github.com/Mogvl/JM-Web/server/config"
	"github.com/Mogvl/JM-Web/server/internal/crawler"
	"github.com/Mogvl/JM-Web/server/internal/database"
	"github.com/gin-gonic/gin"
)

type Router struct {
	engine *gin.Engine
	client *crawler.Client
	db     *database.DB
	config *config.Config

	// 下载任务控制：记录每个任务的取消函数，并用信号量限制并发数
	dlMu     sync.Mutex
	dlCancel map[int]context.CancelFunc
	dlSem    chan struct{}
}

func NewRouter(cfg *config.Config, db *database.DB) *Router {
	client := crawler.NewClient(cfg.JMComic.BaseURL, cfg.JMComic.Auth)

	maxDL := cfg.Download.MaxConcurrent
	if maxDL <= 0 {
		maxDL = 3
	}

	r := &Router{
		client:   client,
		db:       db,
		config:   cfg,
		dlCancel: make(map[int]context.CancelFunc),
		dlSem:    make(chan struct{}, maxDL),
	}

	engine := gin.Default()

	// 生产环境前端由 nginx 同源反代，无需跨域；仅放行本地开发端口。
	allowedOrigins := map[string]bool{
		"http://localhost:5000": true,
		"http://127.0.0.1:5000": true,
	}
	engine.Use(func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if allowedOrigins[origin] {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	r.engine = engine
	r.setupRoutes()
	return r
}

// clientFor 根据当前请求的 Authorization 构造独立的 crawler 客户端副本，
// 每个请求使用自己的 auth，避免全局共享 token 造成多用户串号/越权。
// 请求未带 Authorization 时沿用默认配置（如 JM_AUTH）。
func (r *Router) clientFor(c *gin.Context) *crawler.Client {
	auth := c.GetHeader("Authorization")
	if auth == "" {
		return r.client
	}
	return r.client.WithAuth(auth)
}

func (r *Router) setupRoutes() {
	api := r.engine.Group("/api")
	{
		// 浏览
		api.GET("/search", r.Search)
		api.GET("/index", r.GetIndex)
		api.GET("/latest", r.GetLatest)
		api.GET("/ranking", r.GetRanking)
		api.GET("/comic/:id", r.GetComic)
		api.GET("/comic/:id/chapters", r.GetChapters)
		api.GET("/comic/:id/chapter/:chapterId", r.GetComicChapter)
		api.GET("/comic/:id/progress", r.GetReadingProgress)
		api.POST("/comic/:id/progress", r.SaveReadingProgress)
		api.GET("/chapter/:id", r.GetChapterImages)
		api.GET("/categories", r.GetCategories)
		api.GET("/categories/filter", r.GetCategoryFilter)
		api.GET("/week", r.GetWeekCategories)
		api.GET("/week/filter", r.GetWeekFilter)

		// 评论
		api.GET("/comic/:id/comments", r.GetComments)
		api.GET("/comment/:id/sub", r.GetSubComments)
		api.GET("/comments/mine", r.GetMyComments)
		api.GET("/comments/all", r.GetAllComments)
		api.POST("/comic/:id/comment", r.PostComment)
		api.POST("/comment/:id/reply", r.ReplyComment)

		// 收藏
		api.GET("/favorites", r.GetFavorites)
		api.POST("/favorites", r.AddFavorite)
		api.DELETE("/favorites/:id", r.RemoveFavorite)
		api.POST("/favorite/folder", r.AddFavoriteFolder)
		api.DELETE("/favorite/folder/:fid", r.DelFavoriteFolder)
		api.POST("/favorite/move", r.MoveFavorite)

		// 历史
		api.GET("/history", r.GetHistory)
		api.DELETE("/history/:id", r.DeleteHistory)
		api.DELETE("/history", r.ClearHistory)
		api.GET("/remote-history", r.GetRemoteHistory)
		api.DELETE("/remote-history/:comicId", r.DeleteRemoteHistory)
		api.DELETE("/remote-history", r.ClearRemoteHistory)

		// 下载
		api.POST("/download", r.CreateDownload)
		api.GET("/downloads", r.GetDownloads)
		api.DELETE("/download/:id", r.DeleteDownload)
		api.DELETE("/downloads", r.ClearDownloads)
		api.POST("/download/:id/cancel", r.CancelDownload)
		api.DELETE("/download/:id/file", r.DeleteDownloadAndFile)

		// 用户
		api.POST("/login", r.Login)
		api.POST("/register", r.Register)
		api.POST("/logout", r.Logout)
		api.GET("/captcha", r.GetCaptcha)
		api.GET("/user/info", r.GetUserInfo)
		api.POST("/user/sign", r.Sign)
		api.GET("/doh/config", r.GetDohConfig)
		api.POST("/doh/check", r.CheckDoh)

		// 帮助
		api.GET("/help", r.GetHelp)

		// 图片代理
		api.GET("/image", r.ProxyImage)
	}
}

func (r *Router) Run(addr string) error {
	return r.engine.Run(addr)
}
