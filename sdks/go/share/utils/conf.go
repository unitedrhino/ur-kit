package utils

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
)

var (
	confPrefix     = os.Getenv("confPrefix")
	confSuffix     = os.Getenv("confSuffix")
	commonFileName = "common.yaml"
)

func getFileName(path string) string {
	if confPrefix != "" || confSuffix != "" {
		dir, file := filepath.Split(path)
		files := strings.Split(file, ".")
		if len(files) > 1 && confSuffix != "" {
			file = fmt.Sprintf("%s%s.%s", files[0], confSuffix, files[len(files)-1])
		}
		newPath := filepath.Join(dir, fmt.Sprintf("%s%s", confPrefix, file))
		_, err := os.Stat(newPath)
		if err == nil {
			return newPath
		}
	}
	return ""
}

// LoadOption 控制配置加载行为。
type LoadOption func(*loadOptions)

type loadOptions struct {
	// missingAsEmpty 为 true 时，配置文件不存在按空配置处理（不报错），
	// 供"模块未部署"场景使用（配合服务的 Enable 等开关判断是否启用）。
	missingAsEmpty bool
}

// WithMissingAsEmpty 配置文件不存在时按空配置处理（调用方需配合 Enable 等开关判断）。
func WithMissingAsEmpty() LoadOption {
	return func(o *loadOptions) { o.missingAsEmpty = true }
}

func ConfMustLoad(path string, v any, options ...LoadOption) {
	if err := ConfLoad(path, v, options...); err != nil {
		log.Fatalf("error: config file  %s", err.Error())
	}
}

// ConfLoad 按 ConfMustLoad 的兼容路径规则加载配置，并把读取或解析错误返回给调用方。
// 相对路径会依次检查配置前后缀、当前工作目录和可执行文件所在目录。
func ConfLoad(path string, v any, options ...LoadOption) error {
	if path[0] == '/' { //绝对目录
		newPath := getFileName(path)
		if newPath != "" {
			return Load(newPath, v, options...)
		}
		return Load(path, v, options...)
	}
	//相对目录
	newPath := getFileName(path)
	if newPath != "" {
		return Load(newPath, v, options...)
	}
	_, err := os.Stat(path)
	if err == nil {
		return Load(path, v, options...)
	}
	{
		if strings.HasPrefix(path, "./") {
			path = path[2:]
		}
		dir, err := filepath.Abs(filepath.Dir(os.Args[0]))
		if err != nil {
			return err
		}
		newPath := filepath.Join(dir, path)
		newPath2 := getFileName(newPath)
		if newPath2 != "" {
			return Load(newPath2, v, options...)
		}
		return Load(newPath, v, options...)
	}
}

func GerRealPwd(path string) string {
	if path[0] == '/' {
		return path
	}
	_, err := os.Stat(path)
	if err == nil {
		return path
	}
	if strings.HasPrefix(path, "./") {
		path = path[2:]
	}
	dir, err := filepath.Abs(filepath.Dir(os.Args[0]))
	logx.Must(err)
	newPath := filepath.Join(dir, path)
	return newPath
}

func LoadContent(content []byte, v any) error {
	content = []byte(os.ExpandEnv(string(content)))
	return conf.LoadFromYamlBytes(content, v)
}

func MustLoadContent(content []byte, v any) {
	if err := LoadContent(content, v); err != nil {
		log.Fatalf("error: config file  %s", err.Error())
	}
}

func MustLoad(path string, v any) {
	if err := Load(path, v); err != nil {
		log.Fatalf("error: config file  %s", err.Error())
	}
}

// confCaller 获取调用 conf.go 外部的第一个调用者
func confCaller() string {
	var pc = make([]uintptr, 16)
	n := runtime.Callers(2, pc)
	thisFile := "share/utils/conf.go"
	for i := 0; i < n; i++ {
		f := runtime.FuncForPC(pc[i] - 1)
		file, line := f.FileLine(pc[i] - 1)
		if strings.Contains(file, thisFile) {
			continue
		}
		return fmt.Sprintf("%s:%d", file, line)
	}
	return ""
}

func Load(path string, v any, options ...LoadOption) error {
	opts := &loadOptions{}
	for _, opt := range options {
		opt(opts)
	}
	logx.Infof("Load config from: %s, caller: %s", path, confCaller())
	content, err := os.ReadFile(path)
	if err != nil {
		if opts.missingAsEmpty && os.IsNotExist(err) {
			// 配置文件不存在：按空配置处理（配合调用方 Enable 等开关判断是否启用）
			logx.Infof("config file %s not found, treat as empty config", path)
			content = []byte{}
		} else {
			logx.Errorf("Load config failed, path: %s, err: %v", path, err)
			return err
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		logx.Errorf("Load config failed, get abs path err: %v", err)
		return err
	}
	dir, _ := filepath.Split(abs)
	commonFile := filepath.Join(dir, commonFileName)
	newCommonFile := getFileName(commonFile)
	if newCommonFile != "" {
		cfg, err := os.ReadFile(newCommonFile)
		if err != nil {
			logx.Errorf("Load common config failed, path: %s, err: %v", newCommonFile, err)
			return err
		}
		logx.Infof("load_config_succ cfg:%v comon:%s", path, newCommonFile)
		cfg = append(cfg, '\n')
		content = append(cfg, content...)
	} else {
		cfg, _ := os.ReadFile(commonFile)
		if cfg != nil {
			cfg = append(cfg, '\n')
			content = append(cfg, content...)
			logx.Infof("load_config_succ cfg:%v  comon:%s", path, commonFile)
		} else {
			logx.Infof("load_config_succ  cfg:%v", path)
		}
	}

	content = []byte(expandEnvWithDefaults(string(content)))
	err = conf.LoadFromYamlBytes(content, v)
	if err != nil {
		logx.Errorf("Load config failed, parse yaml err: %v, path: %s, config:[%s]", err, path, content)
	}
	return err
}

// expandEnvWithDefaults 先处理 ${VAR:-default} 语法，再交给 os.ExpandEnv。
// 这样可以在未设置环境变量时提供默认值，同时保留 $VAR / ${VAR} 的原有能力。
func expandEnvWithDefaults(s string) string {
	re := regexp.MustCompile(`\$\{([^}:-]+):-([^}]*)\}`)
	s = re.ReplaceAllStringFunc(s, func(m string) string {
		matches := re.FindStringSubmatch(m)
		if len(matches) < 3 {
			return m
		}
		varName := matches[1]
		defaultVal := matches[2]
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return defaultVal
	})
	return os.ExpandEnv(s)
}
