// 文件说明：加载后端语言资源，并将 HTTP 语言标签匹配到实际资源文件。
package i18ns

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/text/language"
	"gopkg.in/yaml.v3"
)

func init() {
	l, ok := os.LookupEnv("SYS_OS_LANG")
	if !ok {
		l = "zh_CN"
	}
	tags, _, err := language.ParseAcceptLanguage(l)
	logx.Must(err)
	bundle = i18n.NewBundle(tags[0])

}

var bundle *i18n.Bundle

func init() {
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	bundle.RegisterUnmarshalFunc("toml", toml.Unmarshal)
	bundle.RegisterUnmarshalFunc("yaml", yaml.Unmarshal)
}

// InitWithEmbedFS 从嵌入文件系统初始化i18n bundle
func InitWithEmbedFS(LocaleFS embed.FS, dir string) error {
	dirs, err := LocaleFS.ReadDir(dir)
	if err != nil {
		logx.Errorf("读取语言文件目录失败: %v", err)
		return err
	}

	for _, v := range dirs {
		path := dir + "/" + v.Name()
		_, err = bundle.LoadMessageFileFS(LocaleFS, path)
		if err != nil {
			logx.Errorf("加载语言文件失败 %s: %v", path, err)
			continue
		}
		logx.Infof("成功加载语言文件: %s", path)
	}
	return nil
}

// InitWithFS 从文件系统初始化i18n bundle
func InitWithFS(dir string) (map[language.Tag]*i18n.MessageFile, error) {
	dirs, err := os.ReadDir(dir)
	if err != nil { //目录不存在时返回空map
		return map[language.Tag]*i18n.MessageFile{}, nil
	}
	var ret = make(map[language.Tag]*i18n.MessageFile)
	for _, v := range dirs {
		if !(strings.HasSuffix(v.Name(), "json") || strings.HasSuffix(v.Name(), "toml") || strings.HasSuffix(v.Name(), "yaml")) {
			continue
		}
		path := filepath.Join(dir, v.Name())
		mf, err := bundle.LoadMessageFile(path)
		if err != nil {
			logx.Errorf("加载语言文件失败 %s: %v", path, err)
			continue
		}
		ret[mf.Tag] = mf
		logx.Infof("成功加载语言文件: %s", path)
	}
	return ret, nil
}

// localizerLanguages 将请求语言解析为资源查找顺序；简体中文兼容 zh_Hans 和 zh_CN 两类历史文件名。
func localizerLanguages(lang string) []string {
	tags, _, err := language.ParseAcceptLanguage(strings.ReplaceAll(lang, "_", "-"))
	if err != nil || len(tags) == 0 {
		return []string{lang}
	}
	langs := make([]string, 0, len(tags)+1)
	for _, tag := range tags {
		switch tag.String() {
		case "zh", "zh-CN", "zh-Hans", "zh-Hans-CN":
			langs = append(langs, "zh-Hans", "zh-CN")
		default:
			langs = append(langs, tag.String())
		}
	}
	return langs
}

// LocalizeMsgWithLang 按请求语言逐资源标签查找翻译，兼容不同文件名下的同一种语言；全部缺键时返回原始键。
func LocalizeMsgWithLang(lang string, format string, args ...interface{}) string {
	if lang == "" {
		lang = bundle.LanguageTags()[0].String()
	}
	msg := format
	for _, candidate := range localizerLanguages(lang) {
		translated, err := i18n.NewLocalizer(bundle, candidate).LocalizeMessage(&i18n.Message{ID: format})
		if err == nil {
			msg = translated
			break
		}
	}
	if len(args) == 0 {
		return msg
	}
	// 缺键回退到原始键名时键名不含 printf 动词，直接 Sprintf 只会把参数当多余实参追加 %!(EXTRA ...)，
	// 因此仅在命中翻译或格式串本身含动词（历史中文字面量调用）时才拼装参数。
	if msg == format && !strings.Contains(format, "%") {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}
func LocalizeMsg(format string, args ...interface{}) string {
	return LocalizeMsgWithLang(bundle.LanguageTags()[0].String(), format, args...)
}

const contextKey string = "i18n-language"

func SetLangWithCtx(ctx context.Context, lang string) context.Context {
	ctx = context.WithValue(ctx, contextKey, lang)
	return ctx
}

func GetLangWithCtx(ctx context.Context) string {
	v := ctx.Value(contextKey)
	if v == nil {
		return ""
	}
	return v.(string)
}

func LocalizeMsgWithCtx(ctx context.Context, format string, args ...interface{}) string {
	return LocalizeMsgWithLang(GetLangWithCtx(ctx), format, args...)
}
