package gateway

import (
	"sync"
)

// eventBus 是任务事件总线（SSE 用）：处理器在任务开始/结束时广播。
type eventBus struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func newEventBus() *eventBus {
	return &eventBus{subs: map[chan []byte]struct{}{}}
}

// subscribe 返回一个带缓冲的订阅 channel（满了丢旧事件，不阻塞执行）。
func (b *eventBus) subscribe() chan []byte {
	ch := make(chan []byte, 16)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *eventBus) unsubscribe(ch chan []byte) {
	b.mu.Lock()
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
	b.mu.Unlock()
}

// publish 广播一条事件；订阅者缓冲满时丢弃该条（事件是通知，不是账本）。
func (b *eventBus) publish(msg []byte) {
	b.mu.Lock()
	for ch := range b.subs {
		select {
		case ch <- msg:
		default:
		}
	}
	b.mu.Unlock()
}
