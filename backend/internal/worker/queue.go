package worker

import (
	"sync"
	"sync/atomic"
)

// Queue é a fila em memória dos ids de eventos a processar. Ela só acelera: a
// fonte da verdade é o banco, e a varredura reenfileira o que a fila não levou.
type Queue struct {
	mu     sync.RWMutex
	closed bool
	ch     chan int64
	full   atomic.Uint64 // vezes em que Enqueue encontrou a fila cheia
}

func NewQueue(size int) *Queue {
	return &Queue{ch: make(chan int64, size)}
}

// Enqueue tenta colocar id na fila sem bloquear. Devolve false se a fila está
// cheia ou já foi fechada.
func (q *Queue) Enqueue(id int64) bool {
	q.mu.RLock()
	defer q.mu.RUnlock()
	if q.closed {
		return false
	}
	select {
	case q.ch <- id:
		return true
	default:
		q.full.Add(1)
		return false
	}
}

// Len devolve quantos ids estão esperando na fila agora.
func (q *Queue) Len() int { return len(q.ch) }

// FullCount devolve quantas vezes Enqueue falhou por a fila estar cheia
// (fila fechada não conta).
func (q *Queue) FullCount() uint64 { return q.full.Load() }

// Close impede novos envios; o que já está na fila ainda pode ser lido.
// Pode ser chamado mais de uma vez.
func (q *Queue) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.ch)
	}
}
