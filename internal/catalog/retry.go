package catalog

import (
	"context"
	"time"
)

// call 在独立 goroutine 中执行一次阻塞调用，超时或取消时立即返回。
// music-lib 的接口不接收 context，只能这样兜底。
func call[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		value, err := fn()
		ch <- result{value: value, err: err}
	}()

	select {
	case r := <-ch:
		return r.value, r.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

// retry 在调用报错或结果不被 accept 接受时按递增间隔重试。
func retry[T any](ctx context.Context, attempts int, wait time.Duration, fn func() (T, error), accept func(T) bool) (T, error) {
	if attempts < 1 {
		attempts = 1
	}
	var zero T
	var lastErr error

	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		value, err := call(ctx, fn)
		if err == nil && (accept == nil || accept(value)) {
			return value, nil
		}
		lastErr = err
		if i == attempts-1 {
			break
		}
		select {
		case <-time.After(wait * time.Duration(i+1)):
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}
	if lastErr == nil {
		lastErr = ErrEmptyResult
	}
	return zero, lastErr
}
