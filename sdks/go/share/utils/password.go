package utils

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const (
	// BcryptCost bcrypt 成本因子（10 是推荐值，验证耗时约 100ms）
	BcryptCost = 10
	// legacyPwdSalt 旧版（iThings）密码算法的固定盐，与 .gits/old/share/utils/utils.go MakePwd 一致。
	// 从旧系统迁移过来的用户密码仍是旧 MD5 哈希，登录/注册/改密对旧格式凭证需按旧算法处理，故保留该盐。
	legacyPwdSalt = "god17052709767"
)

var sha256HexPasswordPattern = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// legacyMD5HashPattern 旧版密码存储格式：32 位十六进制 MD5 哈希
var legacyMD5HashPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// HashPassword 使用 bcrypt 哈希密码
// password: 明文密码或 SHA256(password) 预处理后的值
// 返回 bcrypt 哈希值，存入数据库
func HashPassword(password string) (string, error) {
	normalized := normalizePasswordForStorage(password)
	bytes, err := bcrypt.GenerateFromPassword([]byte(normalized), BcryptCost)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

// CheckPassword 验证密码
// password: 前端传输的 SHA256(password) 值
// hash: 数据库存储的 bcrypt 哈希值
func CheckPassword(password, hash string) bool {
	if hash == "" {
		return false
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

func normalizePasswordForStorage(password string) string {
	if password == "" {
		return ""
	}
	if sha256HexPasswordPattern.MatchString(password) {
		return strings.ToLower(password)
	}
	return Sha256([]byte(password))
}

// IsLegacyMD5Hash 判定字符串是否为旧版（iThings）32 位十六进制 MD5 哈希格式
// hash: 待判定的字符串
// 返回 true 表示符合旧版密码存储格式
func IsLegacyMD5Hash(hash string) bool {
	return legacyMD5HashPattern.MatchString(hash)
}

// MakeLegacyPwd 按旧版（iThings）算法生成密码哈希，与 .gits/old/share/utils/utils.go MakePwd 逐行一致：
// stored = MD5( (isMd5 ? pwd : MD5(pwd)) + strconv.FormatInt(uid, 8) + legacyPwdSalt )
// 注意：旧代码 strconv.FormatInt(uid, 8) 的第二个参数是进制而非宽度，uid 实际按八进制字符串参与加盐，
// 此处必须原样保留该行为，否则与旧库中已迁移的密码哈希不一致。
// pwd: 客户端上送的密码（isMd5=true 时为已 MD5 的 32 位十六进制，否则为明文）
// uid: 用户 ID（雪花 ID），参与加盐
// isMd5: pwd 是否已经是 MD5 值
// 返回 32 位十六进制旧版密码哈希
func MakeLegacyPwd(pwd string, uid int64, isMd5 bool) string {
	if pwd == "" {
		return ""
	}
	if !isMd5 {
		pwd = MD5V([]byte(pwd))
	}
	strUid := strconv.FormatInt(uid, 8)
	return MD5V([]byte(pwd + strUid + legacyPwdSalt))
}

// CheckPasswordCompat 兼容新旧两套密码存储的登录校验：
//   - stored 为 bcrypt（$2 开头）→ 走 CheckPassword，凭证为新前端 SHA256 值
//   - stored 为旧版 32 位 MD5 → 凭证为 64 位 SHA256 时数学上不可逆，直接返回 false；
//     凭证为 32 位按旧算法 isMd5=true 校验；其余按明文 isMd5=false 校验
//
// credential: 客户端上送的凭证；stored: 数据库存储的密码哈希；uid: 用户 ID（旧算法加盐需要）
// 返回 true 表示校验通过
func CheckPasswordCompat(credential, stored string, uid int64) bool {
	if stored == "" {
		return false
	}
	// bcrypt 哈希以 $2a$ / $2b$ / $2y$ 开头
	if strings.HasPrefix(stored, "$2") {
		return CheckPassword(credential, stored)
	}
	if IsLegacyMD5Hash(stored) {
		if sha256HexPasswordPattern.MatchString(credential) {
			// 新前端 SHA256 凭证无法反推旧 MD5 存储，明确拒绝
			return false
		}
		return MakeLegacyPwd(credential, uid, IsLegacyMD5Hash(credential)) == stored
	}
	return false
}

// HashPasswordCompat 按凭证格式选择存储算法（注册/修改密码/忘记密码统一入口）：
//   - 64 位十六进制（新前端 SHA256 预处理）→ bcrypt 存储
//   - 32 位十六进制（旧客户端 MD5，pwdType=2）→ 旧算法存储（isMd5=true）
//   - 其它（旧客户端明文，pwdType=1）→ 旧算法存储（isMd5=false）
//
// password: 客户端上送的凭证；uid: 用户 ID（旧算法加盐需要，调用前必须已生成）
// 返回数据库存储的密码哈希
func HashPasswordCompat(password string, uid int64) (string, error) {
	if sha256HexPasswordPattern.MatchString(password) {
		return HashPassword(password)
	}
	return MakeLegacyPwd(password, uid, IsLegacyMD5Hash(password)), nil
}
