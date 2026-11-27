package result

type ResponseSuccessBean struct {
	Code int64  `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}
type NullJson struct{}

func Success(data any) *ResponseSuccessBean {
	return &ResponseSuccessBean{200, "success", data}
}

type ResponseErrorBean struct {
	Code   int64  `json:"code"`
	Msg    string `json:"msg"`
	Detail string `json:"detail,omitempty"`
}

func Error(errCode int64, errMsg string) *ResponseErrorBean {
	return &ResponseErrorBean{Code: errCode, Msg: errMsg}
}
