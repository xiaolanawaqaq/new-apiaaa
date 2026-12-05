package controller

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// ListGeneratedImages returns a page of images users generated, newest first.
func ListGeneratedImages(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	filter := model.GeneratedImageFilter{
		ModelName: strings.TrimSpace(c.Query("model_name")),
		Username:  strings.TrimSpace(c.Query("username")),
	}
	if userId, err := strconv.Atoi(c.Query("user_id")); err == nil {
		filter.UserId = userId
	}
	filter.StartAt, _ = strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	filter.EndAt, _ = strconv.ParseInt(c.Query("end_timestamp"), 10, 64)

	images, total, err := model.ListGeneratedImages(filter, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(images)
	common.ApiSuccess(c, pageInfo)
}

// GetGeneratedImageFile streams one stored image to an administrator.
func GetGeneratedImageFile(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	image, err := model.GetGeneratedImage(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if image == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "image not found"})
		return
	}
	if strings.TrimSpace(image.FilePath) == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "this image was only a link"})
		return
	}
	path := service.CapturedImagePath(image.FilePath)
	if _, err := os.Stat(path); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "image file is missing"})
		return
	}
	mimeType := image.MimeType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	c.Header("Content-Type", mimeType)
	// The file never changes once written, so the browser may cache it.
	c.Header("Cache-Control", "private, max-age=86400")
	c.File(path)
}

// ListRequestGeneratedImages returns the images of one relay request, shown in
// the usage log details.
func ListRequestGeneratedImages(c *gin.Context) {
	requestId := strings.TrimSpace(c.Query("request_id"))
	if requestId == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	images, err := model.ListGeneratedImagesByRequest(requestId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": images})
}

// DeleteGeneratedImage removes one image record and its file.
func DeleteGeneratedImage(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	image, err := model.GetGeneratedImage(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if image == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "image not found"})
		return
	}
	if err := model.DeleteGeneratedImageById(id); err != nil {
		common.ApiError(c, err)
		return
	}
	service.DeleteCapturedImageFile(image.FilePath)
	common.ApiSuccess(c, nil)
}

// GetGeneratedImageStats reports the stored image count and size.
func GetGeneratedImageStats(c *gin.Context) {
	stats, err := model.GetGeneratedImageStats(common.GetTimestamp())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, stats)
}
