// 文件说明：私有录制控制、内容许可与签名下载入口的日志保护边界；不改变原请求或鉴权。
package ctxs

// privateRecordingMediaPath 仅匹配可携带私有媒体许可的正式路由，避免正文、签名查询及异常自由值进入日志。
func privateRecordingMediaPath(path string) bool {
	return path == "/api/v1/system/common/download-file" ||
		path == "/api/v1/im/interaction/events" ||
		path == "/api/v1/im/interaction/commands"
}
