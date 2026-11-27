// 本文件负责为 MySQL 注册只跳过主机名匹配、仍严格验证服务端证书链的 TLS 配置。
//
// 配置与安全边界：
//   - 本文件只处理 MySQL；PostgreSQL 使用 DSN 的 sslrootcert，SQLite 不使用网络 TLS。
//   - 自定义 CA 模式必须同时配置 TLSCAFile 和 DSN 参数 tls=cynosdb-ca-chain，缺少任一项都会失败关闭。
//   - MySQL DSN 不能直接表达自定义 CA 文件路径，因此固定名称只是外部启用标记，真实 TLS 配置由代码注册。
//   - tls=true 仍由 MySQL 驱动按系统信任池和主机名校验处理，不会进入本文件的自定义 CA 路径。
//   - 禁止把该模式替换为 tls=skip-verify；本实现虽然省略主机名匹配，但仍校验证书链和 ServerAuth 用途。
package stores

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/unitedrhino/ur-kit/sdks/go/share/conf"
	mysqldriver "github.com/go-sql-driver/mysql"
)

// MySQLTLSConfigCAChain 是 MySQL DSN 启用自定义 CA 证书链校验的外部标记。
// 驱动内部使用带 CA 内容摘要的独立名称，避免同一进程内不同 CA 配置相互覆盖。
const MySQLTLSConfigCAChain = "cynosdb-ca-chain"

// prepareMySQLTLSConfig 校验 TLSCAFile 与外部 TLS 标记必须成对出现，并按 CA 内容派生驱动内部配置名称。
// 未配置 TLSCAFile 时返回 nil，由 MySQL 驱动继续处理无 TLS、tls=true 等原生 DSN 模式。
func prepareMySQLTLSConfig(database conf.Database) (*mysqldriver.Config, error) {
	caFile := strings.TrimSpace(database.TLSCAFile)
	tlsConfigName, err := mysqlDSNTLSConfigName(database.DSN)
	if err != nil {
		return nil, err
	}
	usesCAChainTLS := tlsConfigName == MySQLTLSConfigCAChain

	if caFile == "" {
		if usesCAChainTLS {
			return nil, errors.New("MySQL DSN 已启用证书链 TLS，但未配置 CA 文件")
		}
		return nil, nil
	}
	if !usesCAChainTLS {
		return nil, fmt.Errorf("已配置 MySQL CA 文件，DSN 必须使用 tls=%s", MySQLTLSConfigCAChain)
	}

	tlsConfig, caPEM, err := loadMySQLCAChainTLSConfig(caFile)
	if err != nil {
		return nil, err
	}
	caDigest := sha256.Sum256(caPEM)
	internalTLSName := fmt.Sprintf("%s-%x", MySQLTLSConfigCAChain, caDigest)
	if err := mysqldriver.RegisterTLSConfig(internalTLSName, tlsConfig); err != nil {
		return nil, fmt.Errorf("注册 MySQL TLS 配置失败: %w", err)
	}

	parseDSN, err := mysqlDSNWithTLSConfigName(database.DSN, "false")
	if err != nil {
		return nil, err
	}
	driverConfig, err := mysqldriver.ParseDSN(parseDSN)
	if err != nil {
		return nil, errors.New("MySQL DSN 格式无效")
	}
	driverConfig = driverConfig.Clone()
	driverConfig.TLSConfig = internalTLSName
	driverConfig.TLS = nil
	return driverConfig, nil
}

// newMySQLTLSConnector 创建隔离使用内部 TLS 名称的 MySQL 驱动连接器。
// 返回 usesTLSConnector=false 表示当前配置不需要自定义 CA，调用方应沿用普通 MySQL DSN 初始化。
func newMySQLTLSConnector(database conf.Database) (driver.Connector, *mysqldriver.Config, bool, error) {
	driverConfig, err := prepareMySQLTLSConfig(database)
	if err != nil {
		return nil, nil, false, err
	}
	if driverConfig == nil {
		return nil, nil, false, nil
	}
	connector, err := mysqldriver.NewConnector(driverConfig)
	if err != nil {
		return nil, nil, false, errors.New("创建 MySQL TLS 连接器失败")
	}
	return connector, driverConfig, true, nil
}

// mysqlDSNTLSParam 记录按驱动语义定位后的唯一 TLS 参数。
type mysqlDSNTLSParam struct {
	queryStart int
	partIndex  int
	value      string
	parts      []string
}

// mysqlDSNTLSConfigName 严格提取 DSN 的唯一 TLS 参数，拒绝编码或大小写等价键名。
func mysqlDSNTLSConfigName(dsn string) (string, error) {
	param, err := parseMySQLDSNTLSParam(dsn)
	if err != nil || param.partIndex < 0 {
		return "", err
	}
	return param.value, nil
}

// mysqlDSNWithTLSConfigName 仅替换精确的外部 TLS 启用标记，并保留其他查询参数原文。
func mysqlDSNWithTLSConfigName(dsn, tlsConfigName string) (string, error) {
	param, err := parseMySQLDSNTLSParam(dsn)
	if err != nil {
		return "", err
	}
	if param.partIndex < 0 || param.value != MySQLTLSConfigCAChain {
		return "", fmt.Errorf("MySQL DSN 必须使用 tls=%s", MySQLTLSConfigCAChain)
	}
	param.parts[param.partIndex] = "tls=" + tlsConfigName
	return dsn[:param.queryStart+1] + strings.Join(param.parts, "&"), nil
}

// parseMySQLDSNTLSParam 从数据库路径后的首个问号解析完整查询串并校验 TLS 参数唯一性。
func parseMySQLDSNTLSParam(dsn string) (mysqlDSNTLSParam, error) {
	result := mysqlDSNTLSParam{queryStart: -1, partIndex: -1}
	databasePathStart := strings.LastIndex(dsn, "/")
	if databasePathStart < 0 {
		return result, nil
	}
	relativeQueryStart := strings.IndexByte(dsn[databasePathStart+1:], '?')
	if relativeQueryStart < 0 {
		return result, nil
	}
	result.queryStart = databasePathStart + 1 + relativeQueryStart
	query := dsn[result.queryStart+1:]
	if strings.ContainsRune(query, '?') {
		return result, errors.New("MySQL DSN 查询参数不允许出现多个问号")
	}
	result.parts = strings.Split(query, "&")

	for index, part := range result.parts {
		rawKey, rawValue, hasValue := strings.Cut(part, "=")
		decodedKey, err := url.QueryUnescape(rawKey)
		if err != nil {
			return result, errors.New("MySQL DSN 参数键编码无效")
		}
		if !strings.EqualFold(decodedKey, "tls") {
			continue
		}
		if result.partIndex >= 0 {
			return result, errors.New("MySQL DSN 不允许重复配置 TLS 参数")
		}
		if rawKey != "tls" {
			return result, errors.New("MySQL DSN 的 TLS 参数键必须精确写为 tls")
		}
		if !hasValue || rawValue == "" {
			return result, errors.New("MySQL DSN 的 TLS 参数值不能为空")
		}
		decodedValue, err := url.QueryUnescape(rawValue)
		if err != nil {
			return result, errors.New("MySQL DSN 的 TLS 参数值编码无效")
		}
		if decodedValue == MySQLTLSConfigCAChain && rawValue != MySQLTLSConfigCAChain {
			return result, fmt.Errorf("MySQL DSN 必须精确使用 tls=%s", MySQLTLSConfigCAChain)
		}
		result.partIndex = index
		result.value = rawValue
	}
	return result, nil
}

// newMySQLCAChainTLSConfig 从绝对路径加载 CA，并构造不依赖 DNSName 的服务端证书链校验。
func newMySQLCAChainTLSConfig(caFile string) (*tls.Config, error) {
	tlsConfig, _, err := loadMySQLCAChainTLSConfig(caFile)
	return tlsConfig, err
}

// loadMySQLCAChainTLSConfig 加载 CA 内容并构造对应 TLS 配置，错误中不保留文件路径。
// TLSCAFile 必须指向容器运行时可读的普通文件；宿主机路径若未挂载到容器内将无法使用。
func loadMySQLCAChainTLSConfig(caFile string) (*tls.Config, []byte, error) {
	if !filepath.IsAbs(caFile) {
		return nil, nil, errors.New("MySQL CA 文件必须使用绝对路径")
	}
	cleanPath := filepath.Clean(caFile)
	fileInfo, err := os.Stat(cleanPath)
	if err != nil {
		return nil, nil, mysqlCAFileAccessError("读取 MySQL CA 文件失败", err)
	}
	if !fileInfo.Mode().IsRegular() {
		return nil, nil, errors.New("检查 MySQL CA 文件失败: 不是普通文件")
	}
	caPEM, err := os.ReadFile(cleanPath)
	if err != nil {
		return nil, nil, mysqlCAFileAccessError("读取 MySQL CA 文件失败", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, nil, errors.New("解析 MySQL CA 文件失败")
	}

	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
		// CynosDB 私网证书不匹配连接 IP，因此由 VerifyConnection 接管校验，仅省略主机名匹配。
		// InsecureSkipVerify 在这里不代表放弃证书校验；下方回调仍验证完整证书链、有效期和 ServerAuth 用途。
		InsecureSkipVerify: true, //nolint:gosec // 下方回调仍严格校验证书链和 ServerAuth。
		VerifyConnection: func(state tls.ConnectionState) error {
			return verifyMySQLServerCertificate(roots, state)
		},
	}, caPEM, nil
}

// mysqlCAFileAccessError 将文件系统错误归一化，避免泄露 CA 文件路径。
func mysqlCAFileAccessError(action string, err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%s: 文件不存在", action)
	case errors.Is(err, os.ErrPermission):
		return fmt.Errorf("%s: 权限不足", action)
	default:
		return fmt.Errorf("%s: 文件不可用", action)
	}
}

// verifyMySQLServerCertificate 验证服务端证书由指定 CA 签发且具备 ServerAuth 用途。
func verifyMySQLServerCertificate(roots *x509.CertPool, state tls.ConnectionState) error {
	if len(state.PeerCertificates) == 0 {
		return errors.New("MySQL 服务端未提供证书")
	}
	intermediates := x509.NewCertPool()
	for _, cert := range state.PeerCertificates[1:] {
		intermediates.AddCert(cert)
	}
	_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		return fmt.Errorf("MySQL 服务端证书链校验失败: %w", err)
	}
	return nil
}
