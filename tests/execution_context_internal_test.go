package tests

import (
	"context"
	. "github.com/ctkqiang/pwncamera/internal/functions"
	"testing"
	"time"
)

func TestWithExecutionContextCancelsInterruptContext(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())

	err := WithExecutionContext(parent, func() error {
		ctx, stop := InterruptContext()
		defer stop()

		if ctx.Err() != nil {
			t.Fatalf("取消前 ctx.Err() 应为 nil，实际: %v", ctx.Err())
		}

		cancelParent()

		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("父 context 取消后 interruptContext() 应在超时前结束")
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithExecutionContext 返回意外错误: %v", err)
	}
}
