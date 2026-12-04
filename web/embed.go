// Package web 内嵌前端构建产物(web/public), 编译后的二进制不再依赖外部静态文件。
//
// 前端构建: make build-vue (把 web/vue 构建结果复制到 web/public)。
// 目录中保留了 .gitkeep, 所以即使没有构建前端, 项目也能编译(访问首页时会给出提示)。
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:public
var content embed.FS

// FS 返回以 public 为根的文件系统
func FS() fs.FS {
	sub, err := fs.Sub(content, "public")
	if err != nil {
		panic(err)
	}
	return sub
}
