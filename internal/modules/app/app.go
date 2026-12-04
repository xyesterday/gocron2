package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/setting"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

// HomeEnv 通过该环境变量可以指定应用根目录(conf/、log/ 所在目录)
const HomeEnv = "GOCRON2_HOME"

var (
	// AppDir 应用根目录
	AppDir string
	// ConfDir 配置文件目录
	ConfDir string
	// LogDir 日志目录
	LogDir string
	// AppConfig 配置文件
	AppConfig string
	// Installed 应用是否已安装
	Installed bool
	// Setting 应用配置
	Setting *setting.Setting
	// VersionId 版本号
	VersionId int
	// VersionFile 版本号文件
	VersionFile string
)

// WorkDir 获取应用根目录: 优先使用环境变量 GOCRON2_HOME, 否则是可执行文件所在目录(如果在 bin 目录下则取其上级目录)
func WorkDir() (string, error) {
	if home := strings.TrimSpace(os.Getenv(HomeEnv)); home != "" {
		return filepath.Abs(home)
	}
	execPath, err := os.Executable()
	if err != nil {
		return "", err
	}
	wd := filepath.Dir(execPath)
	if filepath.Base(wd) == "bin" {
		wd = filepath.Dir(wd)
	}

	return wd, nil
}

// InitEnv 初始化。debug 为 true 时输出 DEBUG 日志
func InitEnv(versionString string, debug bool) {
	var err error
	AppDir, err = WorkDir()
	if err != nil {
		logger.Fatal(err)
	}
	ConfDir = filepath.Join(AppDir, "conf")
	LogDir = filepath.Join(AppDir, "log")
	AppConfig = filepath.Join(ConfDir, "app.ini")
	VersionFile = filepath.Join(ConfDir, ".version")
	createDirIfNotExists(ConfDir, LogDir)
	logger.Init(LogDir, debug)
	Installed = IsInstalled()
	VersionId = ToNumberVersion(versionString)
}

// IsInstalled 判断应用是否已安装
func IsInstalled() bool {
	return utils.FileExist(filepath.Join(ConfDir, "install.lock"))
}

// CreateInstallLock 创建安装锁文件
func CreateInstallLock() error {
	f, err := os.Create(filepath.Join(ConfDir, "install.lock"))
	if err != nil {
		logger.Error("创建安装锁文件conf/install.lock失败")
		return err
	}

	return f.Close()
}

// UpdateVersionFile 更新应用版本号文件
func UpdateVersionFile() {
	err := os.WriteFile(VersionFile, []byte(strconv.Itoa(VersionId)), 0644)
	if err != nil {
		logger.Fatal(err)
	}
}

// GetCurrentVersionId 获取应用当前版本号, 从版本号文件中读取
func GetCurrentVersionId() int {
	if !utils.FileExist(VersionFile) {
		return 0
	}

	bytes, err := os.ReadFile(VersionFile)
	if err != nil {
		logger.Fatal(err)
	}

	versionId, err := strconv.Atoi(strings.TrimSpace(string(bytes)))
	if err != nil {
		logger.Fatal(err)
	}

	return versionId
}

// ToNumberVersion 把字符串版本号a.b.c转换为整数版本号abc
//
// 注意: 这是历史格式(1.6.6 => 166), 迁移脚本依赖它, 不要改动。
func ToNumberVersion(versionString string) int {
	versionString = strings.TrimPrefix(versionString, "v")
	v := strings.ReplaceAll(versionString, ".", "")
	if len(v) < 3 {
		v += "0"
	}

	versionId, err := strconv.Atoi(v)
	if err != nil {
		logger.Fatal(err)
	}

	return versionId
}

// 创建不存在的目录
func createDirIfNotExists(path ...string) {
	for _, value := range path {
		if err := os.MkdirAll(value, 0755); err != nil {
			logger.Fatal(fmt.Sprintf("创建目录失败:%s", err.Error()))
		}
	}
}
