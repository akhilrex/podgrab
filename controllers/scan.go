package controllers

import (
	"net/http"
	"os"
	"strconv"

	"github.com/akhilrex/podgrab/service"
	"github.com/gin-gonic/gin"
)

func checkFrequency() int {
	frequency, err := strconv.Atoi(os.Getenv("CHECK_FREQUENCY"))
	if err != nil || frequency < 1 {
		return 30
	}
	return frequency
}

// ScanNow (POST /scan) checks files and feeds and starts downloading
// everything queued, in the background.
func ScanNow(c *gin.Context) {
	service.ScanNow()
	c.JSON(http.StatusAccepted, service.GetScanStatus(checkFrequency()))
}

// GetScanStatus (GET /status) reports what the background jobs are doing and
// how many episodes are queued or failed.
func GetScanStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, service.GetScanStatus(checkFrequency()))
}
