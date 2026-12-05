package iplocation

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLookup(t *testing.T) {
	assert.Equal(t, "中国 江苏省 南京市 南京新锋信息", Lookup("114.114.114.114"))
	assert.Contains(t, Lookup("8.8.8.8"), "United States")
	assert.Equal(t, "内网", Lookup("127.0.0.1"))
	assert.Equal(t, "内网", Lookup("192.168.1.1"))
	assert.Equal(t, "内网", Lookup("::1"))
	assert.Equal(t, "", Lookup(""))
	assert.Equal(t, "", Lookup("not-an-ip"))
	assert.Equal(t, "", Lookup("2001:4860:4860::8888"))
}

func TestFormatRegion(t *testing.T) {
	assert.Equal(t, "中国 湖北省 襄阳市 电信", formatRegion("中国|湖北省|襄阳市|电信|CN"))
	assert.Equal(t, "中国 北京市 联通", formatRegion("中国|北京市|北京市|联通|CN"))
	assert.Equal(t, "", formatRegion("Reserved|Reserved|Reserved|0|0"))
}
