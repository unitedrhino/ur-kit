package conf

import (
	"fmt"

	oss "github.com/aliyun/aliyun-oss-go-sdk/oss"
)

type OssConf struct {
	OssType             string `json:",default=minio,options=minio|aliyun|local|aws|rustfs"` //oss的类型
	AccessKeyID         string `json:",default=root,optional"`                               //账号
	AccessKeySecret     string `json:",default=password,optional"`                           //密码
	PublicBucketName    string `json:",default=public,optional"`                             //公开桶的名称
	TemporaryBucketName string `json:",default=temporary,optional"`                          //临时桶,minio/rustfs模式下对象7天过期由服务端自动清理
	PrivateBucketName   string `json:",default=private,optional"`                            //私有桶的名称
	Location            string `json:",default=localhost:9000,optional"`                     // oss的地址,也叫endPoint
	Region              string `json:",optional"`                                            //区域,aws必填
	UseSSL              bool   `json:",optional"`                                            //是否使用ssl
	CustomHost          string `json:",default=/oss,env=OssCustomHost"`                      //带上host的返回前缀,支持环境变量,如:http://127.0.0.1:7777/oss
	CustomPath          string `json:",default=/oss,optional"`                               //相对路径返回的前缀,minio及local模式使用
	ConnectTimeout      int64  `json:",default=10,optional"`                                 //连接超时 单位秒
	ReadWriteTimeout    int64  `json:",default=10,optional"`                                 //读写超时 单位秒
	StorePath           string `json:",optional,default=../oss"`                             //local模式,文件存储的位置
}

type LocalConf struct {
	OssConf
}

// minio本地存储配置
type MinioConf struct {
	OssConf
}

func (m MinioConf) GetEndPoint() string {
	return m.Location
}

// 阿里云oss配置
type AliYunConf struct {
	OssConf
}

func (a AliYunConf) GenClientOption() []oss.ClientOption {
	options := make([]oss.ClientOption, 0)
	options = append(options, oss.Timeout(a.ConnectTimeout, a.ReadWriteTimeout))
	if a.CustomHost != "" {
		options = append(options, oss.UseCname(true))
	}
	return options
}

func (a AliYunConf) GetEndPoint() string {
	scheme := "https"
	if !a.UseSSL {
		scheme = "http"
	}
	if a.CustomHost == "" {
		return fmt.Sprintf("%s://%s.aliyuncs.com", scheme, a.Location)
	}
	return fmt.Sprintf("%s://%s", scheme, a.CustomHost)
}

// AwsConf 用于所有 S3 兼容对象存储，包括 AWS S3、腾讯云 COS。
//
// 腾讯云 COS 配置示例：
//
//	OssType: aws
//	Region: ap-nanjing
//	Location: cos.ap-nanjing.myqcloud.com
//	UseSSL: true
//	PublicBucketName: public-1258267314
//	PrivateBucketName: private-1258267314
//	TemporaryBucketName: temporary-1258267314
//
// 凭证有两种接法：
//  1. 长期密钥：
//     AccessKeyID + AccessKeySecret
//  2. 临时密钥：
//     AccessKeyID + AccessKeySecret + SessionToken
//
// 说明：
// - 腾讯云 COS 的 S3 兼容 endpoint 使用 cos.<region>.myqcloud.com
// - COS 不支持 path-style，底层会自动切到 virtual-hosted style
// - 若使用 AWS STS，可填写 RoleArn/RoleSessionName/SessionDuration
type AwsConf struct {
	OssConf
	RoleArn         string `json:",optional,env=OssRoleArn"`      // 填写则启用 STS AssumeRole
	RoleSessionName string `json:",default=oss-session,optional"` // STS 会话名
	SessionDuration int32  `json:",default=3600,optional"`        // STS 临时凭证有效期（秒）
	SessionToken    string `json:",optional,env=OssSessionToken"` // 直接传入临时凭证 token（兼容 COS/STS）
}

// rustfs对象存储配置（S3兼容，复用MinIO Go SDK）
type RustfsConf struct {
	OssConf
}

func (r RustfsConf) GetEndPoint() string {
	return r.Location
}

func (a AwsConf) GenClientOption() []oss.ClientOption {
	options := make([]oss.ClientOption, 0)
	options = append(options, oss.Timeout(a.ConnectTimeout, a.ReadWriteTimeout))
	if a.CustomHost != "" {
		options = append(options, oss.UseCname(true))
	}
	return options
}

func (a AwsConf) GetEndPoint() string {
	scheme := "https"
	if !a.UseSSL {
		scheme = "http"
	}
	if a.CustomHost == "" {
		return fmt.Sprintf("%s://%s.aliyuncs.com", scheme, a.Location)
	}
	return fmt.Sprintf("%s://%s", scheme, a.CustomHost)
}
