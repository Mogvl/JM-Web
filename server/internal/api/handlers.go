package api

import (
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/Mogvl/JM-Web/server/internal/model"
	"github.com/gin-gonic/gin"
	log "github.com/sirupsen/logrus"
)

// ==================== 搜索和浏览 ====================

func (r *Router) Search(c *gin.Context) {
	query := c.Query("q")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	sort := c.DefaultQuery("sort", "")

	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "q is required"})
		return
	}

	result, err := r.clientFor(c).Search(query, page, sort)
	if err != nil {
		log.Errorf("Search failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Search failed"})
		return
	}

	c.JSON(http.StatusOK, result)
}

func (r *Router) GetComic(c *gin.Context) {
	id := c.Param("id")

	comic, err := r.clientFor(c).GetComicDetail(id)
	if err != nil {
		log.Errorf("Get comic failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get comic"})
		return
	}

	c.JSON(http.StatusOK, comic)
}

func (r *Router) GetChapters(c *gin.Context) {
	comicID := c.Param("id")

	chapters, err := r.clientFor(c).GetChapters(comicID)
	if err != nil {
		log.Errorf("Get chapters failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get chapters"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"chapters": chapters})
}

// GetComicChapter 按漫画ID+章节ID获取图片（含下载章节场景）
func (r *Router) GetComicChapter(c *gin.Context) {
	comicID := c.Param("id")
	chapterID := c.Param("chapterId")

	// 校验漫画与章节属于同一作品
	detail, err := r.clientFor(c).GetComicDetail(comicID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get comic"})
		return
	}
	found := false
	for _, ch := range detail.Chapters {
		if ch.ID == chapterID {
			found = true
			break
		}
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "chapter not found"})
		return
	}

	images, _, err := r.clientFor(c).GetChapterImages(chapterID)
	if err != nil {
		log.Errorf("Get images failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get images"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"images": images})
}

// GetReadingProgress 获取阅读进度（章节+页码）
func (r *Router) GetReadingProgress(c *gin.Context) {
	comicID := c.Param("id")
	h, err := r.db.GetHistoryByComic(comicID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"chapter_id": "", "page": 0})
		return
	}
	c.JSON(http.StatusOK, gin.H{"chapter_id": h.ChapterID, "page": h.Page, "last_read_at": h.LastReadAt})
}

// SaveReadingProgress 记录阅读进度
func (r *Router) SaveReadingProgress(c *gin.Context) {
	comicID := c.Param("id")
	var req struct {
		ChapterID string `json:"chapter_id"`
		Page      int    `json:"page"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid params"})
		return
	}
	if err := r.db.UpsertHistory(comicID, req.ChapterID, req.Page); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "saved"})
}

func (r *Router) GetChapterImages(c *gin.Context) {
	chapterID := c.Param("id")

	images, _, err := r.clientFor(c).GetChapterImages(chapterID)
	if err != nil {
		log.Errorf("Get images failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get images"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"images": images})
}

func (r *Router) GetCategories(c *gin.Context) {
	categories, blocks, err := r.clientFor(c).GetCategories()
	if err != nil {
		log.Errorf("Get categories failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get categories"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"categories": categories,
		"blocks":     blocks,
	})
}

func (r *Router) GetCategoryFilter(c *gin.Context) {
	category := c.DefaultQuery("category", "0")
	sort := c.DefaultQuery("sort", "mr")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))

	result, err := r.clientFor(c).GetCategoryFilter(category, sort, page)
	if err != nil {
		log.Errorf("Get category filter failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}

	c.JSON(http.StatusOK, result)
}

// ==================== 收藏 ====================

func (r *Router) GetFavorites(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))

	online, folders, err := r.clientFor(c).GetOnlineFavoritesWithFolders(page)
	if err != nil {
		log.Warnf("Get online favorites failed: %v", err)
		c.JSON(http.StatusOK, []interface{}{})
		return
	}

	result := make([]map[string]interface{}, len(online.Items))
	for i, item := range online.Items {
		result[i] = map[string]interface{}{
			"id":       i + 1,
			"comic_id": item.ID,
			"comic": map[string]string{
				"id":        item.ID,
				"title":     item.Title,
				"author":    item.Author,
				"cover_url": item.CoverURL,
			},
			"created_at": "",
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"list":    result,
		"folders": folders,
	})
}

func (r *Router) AddFavorite(c *gin.Context) {
	var req struct {
		ComicID string `json:"comic_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "comic_id required"})
		return
	}

	// 调用 JMComic API 添加收藏
	isFav, err := r.clientFor(c).ToggleFavorite(req.ComicID)
	if err != nil {
		log.Warnf("Toggle favorite failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}

	r.db.AddFavorite(req.ComicID)
	c.JSON(http.StatusOK, gin.H{"message": "Added", "is_favorite": isFav})
}

func (r *Router) RemoveFavorite(c *gin.Context) {
	comicID := c.Param("id")

	// 调用 JMComic API 取消收藏
	_, err := r.clientFor(c).ToggleFavorite(comicID)
	if err != nil {
		log.Warnf("Toggle favorite failed: %v", err)
	}

	r.db.RemoveFavorite(comicID)
	c.JSON(http.StatusOK, gin.H{"message": "Removed"})
}

func (r *Router) AddFavoriteFolder(c *gin.Context) {
	var req struct {
		Name string `json:"name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name required"})
		return
	}
	if err := r.clientFor(c).AddFavoriteFolder(req.Name); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Created"})
}

func (r *Router) DelFavoriteFolder(c *gin.Context) {
	fid := c.Param("fid")
	if err := r.clientFor(c).DelFavoriteFolder(fid); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Deleted"})
}

func (r *Router) MoveFavorite(c *gin.Context) {
	var req struct {
		ComicID  string `json:"comic_id" binding:"required"`
		FolderID string `json:"folder_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "comic_id required"})
		return
	}
	if err := r.clientFor(c).MoveFavoriteToFolder(req.ComicID, req.FolderID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Moved"})
}

// ==================== 历史 ====================

// GetHistory 本地阅读历史（SQLite 持久化）。用于“继续阅读”恢复进度，
// 与远端 watch_list 是两个不同的数据源。
func (r *Router) GetHistory(c *gin.Context) {
	history, err := r.db.GetHistory()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get history"})
		return
	}

	result := make([]map[string]interface{}, len(history))
	for i, item := range history {
		comic := map[string]string{"id": item.ComicID, "title": "", "author": "", "cover_url": ""}
		if item.Comic.ID != "" {
			comic["title"] = item.Comic.Title
			comic["author"] = item.Comic.Author
			comic["cover_url"] = item.Comic.CoverURL
		}
		result[i] = map[string]interface{}{
			"id":           item.ID,
			"comic_id":     item.ComicID,
			"chapter_id":   item.ChapterID,
			"page":         item.Page,
			"comic":        comic,
			"last_read_at": item.LastReadAt.Format(time.RFC3339),
		}
	}
	c.JSON(http.StatusOK, result)
}

// DeleteHistory 删除本地一条历史记录
func (r *Router) DeleteHistory(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))

	if err := r.db.DeleteHistory(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete history"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Deleted"})
}

// ClearHistory 清空本地历史
func (r *Router) ClearHistory(c *gin.Context) {
	if err := r.db.ClearHistory(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to clear history"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Cleared"})
}

// GetRemoteHistory 最近阅读的漫画，来源为远端 watch_list
// 原始站点的 watch_list 接口按“最近阅读的漫画”返回，稳定标识为 comic_id。
func (r *Router) GetRemoteHistory(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))

	online, err := r.clientFor(c).GetOnlineHistory(page)
	if err != nil {
		c.JSON(http.StatusOK, []interface{}{})
		return
	}

	result := make([]map[string]interface{}, len(online.Items))
	for i, item := range online.Items {
		result[i] = map[string]interface{}{
			"idx":          i + 1, // 展示用序号，非删除标识
			"comic_id":     item.ID,
			"comic":        map[string]string{"id": item.ID, "title": item.Title, "author": item.Author, "cover_url": item.CoverURL},
			"last_read_at": "",
		}
	}
	c.JSON(http.StatusOK, result)
}

// DeleteRemoteHistory 删除远端历史中的单条记录（以 comic_id 为稳定标识）
func (r *Router) DeleteRemoteHistory(c *gin.Context) {
	comicID := c.Param("comicId")
	if comicID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "comicId required"})
		return
	}
	if err := r.clientFor(c).DeleteWatchListItem(comicID); err != nil {
		log.Errorf("Delete remote history failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete remote history"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Deleted"})
}

// ClearRemoteHistory 清空远端历史
func (r *Router) ClearRemoteHistory(c *gin.Context) {
	if err := r.clientFor(c).ClearWatchList(); err != nil {
		log.Errorf("Clear remote history failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to clear remote history"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Cleared"})
}

// ==================== 下载 ====================

func (r *Router) CreateDownload(c *gin.Context) {
	var req struct {
		ComicID  string   `json:"comic_id" binding:"required"`
		Title    string   `json:"title"`
		Author   string   `json:"author"`
		Cover    string   `json:"cover"`
		Format   string   `json:"format"`
		Chapters []string `json:"chapters"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || !validID(req.ComicID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid comic_id"})
		return
	}
	format, ok := normalizeFormat(req.Format)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid format"})
		return
	}
	for _, ch := range req.Chapters {
		if !validID(ch) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid chapter id"})
			return
		}
	}

	// 保存漫画信息到数据库
	r.db.SaveComic(&model.Comic{
		ID:       req.ComicID,
		Title:    req.Title,
		Author:   req.Author,
		CoverURL: req.Cover,
	})

	dl, err := r.db.CreateDownload(req.ComicID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create download"})
		return
	}

	req.Format = format
	r.db.SetDownloadFormat(dl.ID, req.Format)
	go r.processDownload(dl.ID, req.ComicID, req.Format, req.Chapters, c.GetHeader("Authorization"))

	c.JSON(http.StatusOK, dl)
}

// CancelDownload 停止下载：取消正在运行（或排队中）的下载任务并标记为失败
func (r *Router) CancelDownload(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	r.cancelDownload(id)
	if err := r.db.UpdateDownload(id, "failed", 0, 0); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Cancelled"})
}

// DeleteDownloadAndFile 删除下载记录及已下载文件
func (r *Router) DeleteDownloadAndFile(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	dl, err := r.db.GetDownload(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	// 仅删除下载目录内的文件，防止异常路径误删其他数据
	if dl.FilePath != "" && r.isInsideDownloadDir(dl.FilePath) {
		os.RemoveAll(dl.FilePath)
	}
	if err := r.db.DeleteDownload(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Deleted"})
}

func (r *Router) GetDownloads(c *gin.Context) {
	downloads, err := r.db.GetDownloads()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get downloads"})
		return
	}
	c.JSON(http.StatusOK, downloads)
}

func (r *Router) DeleteDownload(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := r.db.DeleteDownload(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete download"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Deleted"})
}

func (r *Router) ClearDownloads(c *gin.Context) {
	if err := r.db.ClearDownloads(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to clear downloads"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Cleared"})
}

// ==================== 排行榜 ====================

func (r *Router) GetIndex(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))

	promoteMap, err := r.clientFor(c).GetIndexInfo(page)
	if err != nil {
		result, err2 := r.clientFor(c).GetLatest(page)
		if err2 != nil {
			c.JSON(http.StatusOK, gin.H{"latest": []interface{}{}})
			return
		}
		c.JSON(http.StatusOK, gin.H{"latest": result.Items})
		return
	}

	c.JSON(http.StatusOK, promoteMap)
}

func (r *Router) GetLatest(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))

	result, err := r.clientFor(c).GetLatest(page)
	if err != nil {
		log.Errorf("Get latest failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}

	c.JSON(http.StatusOK, result)
}

func (r *Router) GetRanking(c *gin.Context) {
	rankType := c.DefaultQuery("type", "daily")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))

	result, err := r.clientFor(c).GetRanking(rankType, page)
	if err != nil {
		log.Errorf("Get ranking failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get ranking"})
		return
	}

	c.JSON(http.StatusOK, result)
}

// ==================== 评论 ====================

func (r *Router) GetComments(c *gin.Context) {
	comicID := c.Param("id")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))

	comments, err := r.clientFor(c).GetComments(comicID, page)
	if err != nil {
		log.Errorf("Get comments failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get comments"})
		return
	}

	c.JSON(http.StatusOK, comments)
}

func (r *Router) GetSubComments(c *gin.Context) {
	commentID := c.Param("id")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))

	comments, err := r.clientFor(c).GetSubComments(commentID, page)
	if err != nil {
		log.Errorf("Get sub comments failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get sub comments"})
		return
	}

	c.JSON(http.StatusOK, comments)
}

func (r *Router) GetMyComments(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	comments, err := r.clientFor(c).GetMyComments(page)
	if err != nil {
		log.Errorf("Get my comments failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, comments)
}

func (r *Router) GetAllComments(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	comments, err := r.clientFor(c).GetAllComments(page)
	if err != nil {
		log.Errorf("Get all comments failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, comments)
}

func (r *Router) PostComment(c *gin.Context) {
	comicID := c.Param("id")
	var req struct {
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "content required"})
		return
	}
	if err := r.clientFor(c).SendComment(comicID, req.Content, ""); err != nil {
		log.Errorf("Post comment failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Commented"})
}

func (r *Router) ReplyComment(c *gin.Context) {
	commentID := c.Param("id")
	var req struct {
		ComicID string `json:"comic_id" binding:"required"`
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid params"})
		return
	}
	if err := r.clientFor(c).SendComment(req.ComicID, req.Content, commentID); err != nil {
		log.Errorf("Reply comment failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Replied"})
}

// ==================== DoH ====================

func (r *Router) GetDohConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"dns": []string{
			"https://dns.alidns.com/dns-query",
			"https://doh.pub/dns-query",
			"https://1.1.1.1/dns-query",
			"https://8.8.8.8/dns-query",
		},
		"enabled": false,
	})
}

func (r *Router) CheckDoh(c *gin.Context) {
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.URL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "url required"})
		return
	}
	// 简单探测 DoH 可达性（仅允许公网地址，避免 SSRF）
	if _, err := validateOutboundURL(req.URL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid url"})
		return
	}
	resp, err := outboundHTTPClient.Get(req.URL)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"reachable": false})
		return
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	c.JSON(http.StatusOK, gin.H{"reachable": true})
}

// ==================== 用户 ====================

func (r *Router) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username and password required"})
		return
	}

	userData, err := r.client.WithAuth("").Login(req.Username, req.Password)
	if err != nil {
		log.Errorf("Login failed: %v", err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Login failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":      userData.JWTToken,
		"username":   userData.Username,
		"coins":      userData.Coin,
		"level":      userData.Level,
		"level_name": userData.LevelName,
		"avatar":     userData.Photo,
		"favorites":  userData.AlbumFavorites,
	})
}

func (r *Router) Register(c *gin.Context) {
	var req struct {
		Username        string `json:"username" binding:"required"`
		Email           string `json:"email" binding:"required"`
		Password        string `json:"password" binding:"required"`
		PasswordConfirm string `json:"password_confirm" binding:"required"`
		Gender          string `json:"gender"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid params"})
		return
	}

	if req.Gender == "" {
		req.Gender = "Male"
	}

	err := r.clientFor(c).Register(req.Username, req.Email, req.Password, req.PasswordConfirm, req.Gender)
	if err != nil {
		log.Errorf("Register failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Register failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Register success"})
}

// GetUserInfo 使用当前请求 Authorization 中的 token 获取远端用户资料。
func (r *Router) GetUserInfo(c *gin.Context) {
	info, err := r.clientFor(c).GetUserInfo()
	if err != nil {
		log.Errorf("Get user info failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user info"})
		return
	}

	c.JSON(http.StatusOK, info)
}

func (r *Router) Sign(c *gin.Context) {
	err := r.clientFor(c).Sign()
	if err != nil {
		log.Errorf("Sign failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Sign failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Signed"})
}

// Logout 登出：服务端不保存会话，token 由客户端自行丢弃
func (r *Router) Logout(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"message": "Logged out"})
}

// GetCaptcha 获取注册验证码
func (r *Router) GetCaptcha(c *gin.Context) {
	img, err := r.clientFor(c).GetCaptcha()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code_img": img})
}

// ==================== 每周必看 ====================

func (r *Router) GetWeekCategories(c *gin.Context) {
	cats, err := r.clientFor(c).GetWeekCategories()
	if err != nil {
		log.Errorf("Get week categories failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, cats)
}

func (r *Router) GetWeekFilter(c *gin.Context) {
	id := c.Query("id")
	catType := c.DefaultQuery("type", "manga")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))

	result, err := r.clientFor(c).GetWeekFilter(id, catType, page)
	if err != nil {
		log.Errorf("Get week filter failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed"})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (r *Router) GetHelp(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"version": "1.0.0",
		"faq": []map[string]string{
			{"q": "如何搜索漫画？", "a": "在顶部搜索框输入关键词，按回车即可搜索。"},
			{"q": "如何收藏漫画？", "a": "在漫画详情页点击收藏按钮。"},
			{"q": "如何下载漫画？", "a": "在漫画详情页点击下载按钮，下载任务会添加到下载管理中。"},
			{"q": "如何切换阅读模式？", "a": "在设置页面可以切换滚动/翻页模式。"},
		},
	})
}

// ==================== 图片代理 ====================

func (r *Router) ProxyImage(c *gin.Context) {
	imgURL := c.Query("url")
	if imgURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "url required"})
		return
	}
	if _, err := validateOutboundURL(imgURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid url"})
		return
	}

	req, err := http.NewRequest("GET", imgURL, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid url"})
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", r.config.JMComic.BaseURL)

	resp, err := outboundHTTPClient.Do(req)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "fetch failed"})
		return
	}
	defer resp.Body.Close()

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/jpeg"
	}
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "public, max-age=86400")
	c.Status(resp.StatusCode)
	io.Copy(c.Writer, io.LimitReader(resp.Body, 64<<20))
}

// processDownload moved to download_handler.go (uses Python jmcomic library)
