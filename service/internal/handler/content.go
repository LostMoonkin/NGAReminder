package handler

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/url"
	"ngareminder/service/internal/logging"
	"ngareminder/service/internal/repository"
	"ngareminder/service/internal/service"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) contentRoutes(router *gin.Engine) {
	router.GET("/admin/users/:uid", h.userContent)
	router.GET("/api/v1/users/:uid/posts", h.authorizeAPI, h.userContent)
	router.GET("/admin/exports", h.exportTasks)
	router.GET("/admin/exports/tasks/:id/download", h.downloadExportTask)
	api := router.Group("/api/v1", h.authorizeAPI)
	api.GET("/export-tasks", h.exportTasks)
	api.GET("/export-tasks/:id", h.exportTask)
	api.GET("/export-tasks/:id/download", h.downloadExportTask)
	for _, prefix := range []string{"/admin", "/api/v1"} {
		group := router.Group(prefix)
		if prefix == "/api/v1" {
			group.Use(h.authorizeAPI)
		}
		group.GET("/exports/:kind/:id", h.exportContent)
		group.GET("/users", h.users)
		group.GET("/resources", h.resources)
		group.POST("/resources", h.saveResourceSettings)
		group.POST("/resources/redownload", h.redownloadResources)
		group.POST("/resources/ignore", h.ignoreResources)
		group.POST("/resources/migrate", h.migrateResources)
		group.POST("/resources/cleanup", h.cleanupResources)
		group.GET("/assets/*name", h.asset)
	}
}
func (h *Handler) userContent(c *gin.Context) {
	uid, ok := h.id(c, "uid")
	if !ok {
		return
	}
	h.renderContent(c, "users", uid)
}
func (h *Handler) renderContent(c *gin.Context, kind string, id int64) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > int(^uint(0)>>1)/50 {
		h.problem(c, service.InvalidInput("页码必须为有效正整数"))
		return
	}
	searchBy, hasBy := c.GetQuery("search_by")
	searchQuery, hasQuery := c.GetQuery("q")
	search := service.ContentSearch{
		By:       searchBy,
		Query:    searchQuery,
		Provided: hasBy || hasQuery,
	}
	data, err := h.monitor.Content(c.Request.Context(), kind, id, page, search)
	if err != nil {
		h.problem(c, err)
		return
	}
	if isAPI(c) {
		c.JSON(http.StatusOK, data)
		return
	}
	pageURL := func(target int) string {
		q := url.Values{}
		if data.SearchQuery != "" {
			q.Set("search_by", data.SearchBy)
			q.Set("q", data.SearchQuery)
		}
		q.Set("page", strconv.Itoa(target))
		return "?" + q.Encode()
	}
	var firstURL, previousURL, nextURL, lastURL string
	if page > 1 {
		firstURL = pageURL(1)
		if data.TotalPages > 0 && page <= data.TotalPages {
			previousURL = pageURL(page - 1)
		}
	}
	if data.TotalPages > 0 && page < data.TotalPages {
		nextURL = pageURL(page + 1)
	}
	if data.TotalPages > 1 && page != data.TotalPages {
		lastURL = pageURL(data.TotalPages)
	}
	selectedSearchBy := "uid"
	if data.SearchBy != "" {
		selectedSearchBy = data.SearchBy
	} else if strings.TrimSpace(search.By) == "author" {
		selectedSearchBy = "author"
	}
	clearSearchURL := ""
	if data.TID > 0 {
		clearSearchURL = fmt.Sprintf("/admin/threads/%d", data.TID)
	}
	jumpValue := page
	if data.TotalPages > 0 && jumpValue > data.TotalPages {
		jumpValue = data.TotalPages
	}
	h.render(c, http.StatusOK, "posts", gin.H{
		"Data":             data,
		"FirstURL":         firstURL,
		"PreviousURL":      previousURL,
		"NextURL":          nextURL,
		"LastURL":          lastURL,
		"ShowJump":         data.TotalPages > 1 || (data.TotalPages > 0 && page > data.TotalPages),
		"JumpValue":        jumpValue,
		"SelectedSearchBy": selectedSearchBy,
		"HasSearch":        data.SearchQuery != "",
		"ClearSearchURL":   clearSearchURL,
		"AsyncThreshold":   h.monitor.Exports().Threshold(),
		"RetentionDays":    h.monitor.Exports().RetentionDays(),
		"TraceID":          logging.TraceID(c.Request.Context()),
	})
}
func exportContentMIME(format string) string {
	if format == "zip" {
		return "application/zip"
	}
	return "text/markdown; charset=utf-8"
}
func attachExportTaskURLs(task *repository.ExportTask) {
	task.StatusURL = fmt.Sprintf("/api/v1/export-tasks/%d", task.ID)
	task.DownloadURL = fmt.Sprintf("/api/v1/export-tasks/%d/download", task.ID)
}
func (h *Handler) exportContent(c *gin.Context) {
	if !h.longResponse(c) {
		return
	}
	id, ok := h.id(c, "id")
	if !ok {
		return
	}
	uids := append([]string{}, c.QueryArray("uids")...)
	uids = append(uids, c.QueryArray("author_uids")...)
	input := service.ExportInput{
		Format:     c.DefaultQuery("format", "markdown"),
		StartAt:    c.Query("start_at"),
		EndAt:      c.Query("end_at"),
		AuthorUIDs: uids,
	}
	result, err := h.monitor.StartExport(c.Request.Context(), c.Param("kind"), id, input)
	if err != nil {
		h.problem(c, err)
		return
	}
	if result.Task != nil {
		attachExportTaskURLs(result.Task)
		if isAPI(c) {
			c.Header("Location", result.Task.StatusURL)
			c.JSON(http.StatusAccepted, result.Task)
			return
		}
		c.Redirect(http.StatusSeeOther, fmt.Sprintf("/admin/exports?created=%d", result.Task.ID))
		return
	}
	defer func() {
		if e := h.monitor.RemoveExport(c.Request.Context(), result.File); e != nil {
			_ = c.Error(e)
		}
	}()
	c.Header("Content-Type", exportContentMIME(result.Format))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, result.Filename))
	if err = h.monitor.SendExport(c.Request.Context(), c.Writer, result.File); err != nil {
		_ = c.Error(err)
	}
}
func (h *Handler) exportTasks(c *gin.Context) {
	tasks, err := h.monitor.Exports().List(c.Request.Context())
	if err != nil {
		h.problem(c, err)
		return
	}
	for i := range tasks {
		attachExportTaskURLs(&tasks[i])
	}
	if isAPI(c) {
		c.JSON(http.StatusOK, gin.H{
			"tasks":                  tasks,
			"async_export_threshold": h.monitor.Exports().Threshold(),
			"export_retention_days":  h.monitor.Exports().RetentionDays(),
		})
		return
	}
	createdID, _ := strconv.ParseInt(c.Query("created"), 10, 64)
	if createdID < 0 {
		createdID = 0
	}
	hasActive := false
	for _, task := range tasks {
		if task.Status == "queued" || task.Status == "running" {
			hasActive = true
			break
		}
	}
	h.render(c, http.StatusOK, "exports", gin.H{
		"Tasks":          tasks,
		"CreatedID":      createdID,
		"HasActive":      hasActive,
		"AsyncThreshold": h.monitor.Exports().Threshold(),
		"RetentionDays":  h.monitor.Exports().RetentionDays(),
		"TraceID":        logging.TraceID(c.Request.Context()),
	})
}
func (h *Handler) exportTask(c *gin.Context) {
	id, ok := h.id(c, "id")
	if !ok {
		return
	}
	task, err := h.monitor.Exports().Task(c.Request.Context(), id)
	if err != nil {
		h.problem(c, err)
		return
	}
	attachExportTaskURLs(&task)
	c.JSON(http.StatusOK, task)
}
func (h *Handler) downloadExportTask(c *gin.Context) {
	if !h.longResponse(c) {
		return
	}
	id, ok := h.id(c, "id")
	if !ok {
		return
	}
	task, file, info, err := h.monitor.Exports().OpenDownload(c.Request.Context(), id)
	if err != nil {
		h.problem(c, err)
		return
	}
	defer file.Close()
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", exportContentMIME(task.Format))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, task.DownloadName))
	http.ServeContent(c.Writer, c.Request, task.DownloadName, info.ModTime(), file)
}
func (h *Handler) resources(c *gin.Context) {
	data, err := h.monitor.Resources().Scan(c.Request.Context())
	if err != nil {
		h.problem(c, err)
		return
	}
	if isAPI(c) {
		c.JSON(200, data)
		return
	}
	settings, err := h.admin.Settings(c.Request.Context())
	if err != nil {
		h.problem(c, err)
		return
	}
	h.render(c, 200, "resources", gin.H{"Data": data, "Settings": settings, "TraceID": logging.TraceID(c.Request.Context())})
}
func (h *Handler) saveResourceSettings(c *gin.Context) {
	var input struct {
		Enabled bool `json:"download_enabled" form:"download_enabled"`
	}
	var err error
	if isAPI(c) {
		err = c.ShouldBindJSON(&input)
	} else {
		err = c.ShouldBind(&input)
	}
	if err != nil {
		h.problem(c, service.InvalidInput("资源设置格式无效"))
		return
	}
	if err = h.monitor.Resources().SaveSettings(c.Request.Context(), input.Enabled); err != nil {
		h.problem(c, err)
		return
	}
	h.respond(c, 200, gin.H{"download_enabled": input.Enabled}, "/admin/resources")
}
func (h *Handler) redownloadResources(c *gin.Context) {
	if !h.longResponse(c) {
		return
	}
	urls, ok := h.resourceSelection(c)
	if !ok {
		return
	}
	count, err := h.monitor.Resources().Redownload(c.Request.Context(), urls)
	if err != nil {
		h.problem(c, err)
		return
	}
	h.respond(c, 200, gin.H{"downloaded": count}, "/admin/resources")
}
func (h *Handler) ignoreResources(c *gin.Context) {
	urls, ok := h.resourceSelection(c)
	if !ok {
		return
	}
	count, err := h.monitor.Resources().Ignore(c.Request.Context(), urls)
	if err != nil {
		h.problem(c, err)
		return
	}
	h.respond(c, 200, gin.H{"ignored": count}, "/admin/resources")
}
func (h *Handler) resourceSelection(c *gin.Context) ([]string, bool) {
	var input struct {
		URLs []string `json:"urls" form:"urls"`
	}
	var err error
	if isAPI(c) {
		err = c.ShouldBindJSON(&input)
	} else {
		err = c.ShouldBind(&input)
	}
	if err != nil {
		h.problem(c, service.InvalidInput("资源选择格式无效"))
		return nil, false
	}
	return input.URLs, true
}
func (h *Handler) cleanupResources(c *gin.Context) {
	var input struct {
		Confirm bool `json:"confirm" form:"confirm"`
	}
	var err error
	if isAPI(c) {
		err = c.ShouldBindJSON(&input)
	} else {
		err = c.ShouldBind(&input)
	}
	if err != nil {
		h.problem(c, service.InvalidInput("请确认资源清理"))
		return
	}
	count, err := h.monitor.Resources().Cleanup(c.Request.Context(), input.Confirm)
	if err != nil {
		h.problem(c, err)
		return
	}
	h.respond(c, 200, gin.H{"removed": count}, "/admin/resources")
}
func (h *Handler) migrateResources(c *gin.Context) {
	if !h.longResponse(c) {
		return
	}
	result, err := h.monitor.Resources().MigrateLegacy(c.Request.Context())
	if err != nil {
		h.problem(c, err)
		return
	}
	h.respond(c, 200, result, "/admin/resources")
}
func (h *Handler) asset(c *gin.Context) {
	file, err := h.monitor.Resources().Open(c.Request.Context(), strings.TrimPrefix(c.Param("name"), "/"))
	if err != nil {
		h.problem(c, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		h.problem(c, logging.Wrap(err, "inspect asset response"))
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", "attachment")
	http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), file)
}

// 批量导出/资源补下载/历史资源迁移不受普通响应的 30 秒写入期限截断，仍随客户端断开取消。
func (h *Handler) longResponse(c *gin.Context) bool {
	err := http.NewResponseController(c.Writer).SetWriteDeadline(time.Time{})
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		h.problem(c, logging.Wrap(err, "clear batch response write deadline"))
		return false
	}
	return true
}

func (h *Handler) users(c *gin.Context) {
	users, err := h.monitor.Users(c.Request.Context())
	if err != nil {
		h.problem(c, err)
		return
	}
	if isAPI(c) {
		c.JSON(200, gin.H{"users": users})
		return
	}
	h.render(c, 200, "users", gin.H{"Users": users, "TraceID": logging.TraceID(c.Request.Context())})
}
