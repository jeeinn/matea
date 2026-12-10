package dispatcher

import (
	"fmt"
	"strings"

	"github.com/jeeinn/matea/internal/store"
)

// OutputSink 抽象任务执行结束后的写回目标，解耦 Executor 与单一 Gitea 评论写回路径。
//
// 默认路由（OutputSink == "" 或 "vcs"）走 vcsOutputSink，保持既有 Gitea 写回行为 100% 不变；
// 独立 Mission 的前期架构/分析/调研/PPT 等无外部 Issue 任务可通过 "mission_doc" 等自定义 Sink
// 将产物写回 Mission 文档库并推进工作流，而不触发 Gitea API。
type OutputSink interface {
	Name() string
	WriteResult(task *store.Task) error
	WriteFailure(task *store.Task, taskErr error) error
	WritePartialFailure(task *store.Task, wbErr error) error
}

// vcsOutputSink 是默认写回实现，复用 Executor 现有的 Gitea 写回与状态卡逻辑。
type vcsOutputSink struct {
	exec *Executor
}

func (s *vcsOutputSink) Name() string {
	return store.OutputSinkVCS
}

func (s *vcsOutputSink) WriteResult(task *store.Task) error {
	return s.exec.writeBackToGitea(task)
}

func (s *vcsOutputSink) WriteFailure(task *store.Task, taskErr error) error {
	return s.exec.writeFailureToGitea(task, taskErr)
}

func (s *vcsOutputSink) WritePartialFailure(task *store.Task, wbErr error) error {
	return s.exec.writePartialFailureComment(task, wbErr)
}

// RegisterOutputSink 注册或覆盖指定名称的任务写回目标（如 store.OutputSinkMissionDoc）。
func (e *Executor) RegisterOutputSink(name string, sink OutputSink) {
	key := strings.TrimSpace(name)
	if key == "" || sink == nil {
		return
	}
	e.sinkMu.Lock()
	if e.outputSinks == nil {
		e.outputSinks = make(map[string]OutputSink)
	}
	e.outputSinks[key] = sink
	e.sinkMu.Unlock()
}

// resolveOutputSink 根据 task.OutputSink 解析本次任务的写回实现。
// 空值与 "vcs" 默认回落到内置 vcsOutputSink（若调用方显式注册了 "vcs" 则优先使用覆盖项）。
func (e *Executor) resolveOutputSink(task *store.Task) (OutputSink, error) {
	sinkName := ""
	if task != nil {
		sinkName = strings.TrimSpace(task.OutputSink)
	}
	if sinkName == "" {
		sinkName = store.OutputSinkVCS
	}

	e.sinkMu.RLock()
	sink := e.outputSinks[sinkName]
	e.sinkMu.RUnlock()
	if sink != nil {
		return sink, nil
	}
	if sinkName == store.OutputSinkVCS {
		return &vcsOutputSink{exec: e}, nil
	}
	return nil, fmt.Errorf("output sink %q is not registered", sinkName)
}
