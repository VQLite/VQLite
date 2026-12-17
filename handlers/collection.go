package handlers

import (
	"net/http"
	"strconv"
	"vqlite/config"
	"vqlite/core"

	"github.com/gin-gonic/gin"
)

func GetHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":    "ok",
		"remote_ip": c.RemoteIP(),
		"client_ip": c.ClientIP(),
	})
}

func VQLiteStatistics(c *gin.Context) {
	vqliteStatistics := core.Statistics()
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"data":   vqliteStatistics,
	})
}

func CreateCollection(c *gin.Context) {

	var newCol core.CreateCollectionRequest

	if err := c.BindJSON(&newCol); err != nil {
		abortBadRequest(c, err)
		return
	}
	collectionName := c.Param("target")
	if collectionName != "" {
		newCol.Name = collectionName
	}
	col, err := core.CreateCollection(newCol.Name, newCol.Dim)
	if err != nil {
		abortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"data":   col.Statistics(),
	})

}

func DropCollection(c *gin.Context) {
	collectionName := c.Param("target")
	if err := core.DropCollection(collectionName); err != nil {
		abortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}

func applyRerankQueryFallback(c *gin.Context, opt *core.QueryOpt) error {
	if opt.Rerank != nil {
		return nil
	}
	q := c.Query("rerank")
	if q == "" {
		return nil
	}
	v, err := strconv.Atoi(q)
	if err != nil {
		return core.ErrInvalidArgument("invalid rerank query parameter: %s", q)
	}
	opt.Rerank = core.IntPtr(v)
	return nil
}

func SearchCollection(c *gin.Context) {
	collectionName := c.Param("target")
	var searchReq core.SearchRequest
	if err := c.BindJSON(&searchReq); err != nil {
		abortBadRequest(c, err)
		return
	}
	if err := applyRerankQueryFallback(c, &searchReq.Opt); err != nil {
		abortWithError(c, err)
		return
	}

	result, err := core.SearchCollection(collectionName, searchReq.Vectors, searchReq.Opt)
	if err != nil {
		abortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"data":   result,
	})
}

func TrainCollection(c *gin.Context) {
	collectionName := c.Param("target")
	var trainReq core.TrainRequest

	if err := c.BindJSON(&trainReq); err != nil {
		abortBadRequest(c, err)
		return
	}

	if err := core.TrainCollection(collectionName, trainReq.Threads, trainReq.IgnoreCheck); err != nil {
		abortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})

}

func DumpCollection(c *gin.Context) {
	collectionName := c.Param("target")

	if err := core.DumpCollection(collectionName); err != nil {
		abortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}

func DumpCollectionMetadata(c *gin.Context) {
	collectionName := c.Param("target")

	if err := core.DumpCollectionMetadata(collectionName); err != nil {
		abortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}
func DumpCollectionIndex(c *gin.Context) {
	collectionName := c.Param("target")

	if err := core.DumpCollectionIndex(collectionName); err != nil {
		abortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}

func LoadCollection(c *gin.Context) {
	collectionName := c.Param("target")

	if err := core.LoadCollection(collectionName); err != nil {
		abortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})

}
func DetachCollection(c *gin.Context) {
	collectionName := c.Param("target")

	if err := core.DetachCollection(collectionName); err != nil {
		abortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})

}
func SearchMultipleCollections(c *gin.Context) {
	var searchReq core.MultipleCollectionSearchRequest
	if err := c.BindJSON(&searchReq); err != nil {
		abortBadRequest(c, err)
		return
	}
	if err := applyRerankQueryFallback(c, &searchReq.Opt); err != nil {
		abortWithError(c, err)
		return
	}
	collectionNames := searchReq.Collections

	result, err := core.SearchMultipleCollections(collectionNames, searchReq.Vectors, searchReq.Opt)
	if err != nil {
		abortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"data":   result,
	})
}

func UpdateConfig(c *gin.Context) {
	var req core.UpdateConfigRequest
	if err := c.BindJSON(&req); err != nil {
		abortBadRequest(c, err)
		return
	}
	if req.SegmentVectorMaxSize > 0 {
		config.UpdateSegmentVectorMaxSize(req.SegmentVectorMaxSize)
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "message": "config updated"})
}
