package jobs

// OnFailed 是任务试满次数、最后失败时要做的事（报给发布中心，见 cmd/wanmory/main.go）；可以为空。
// 在 worker 里调用，不能花时间
var OnFailed func(jobType string, err error)
