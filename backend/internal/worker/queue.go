package worker

import "sync"

// Queue é a fila em memória dos ids de eventos a processar. Ela só acelera: a
// fonte da verdade é o banco, e a varredura reenfileira o que a fila não levou.
type Queue struct {
	mu     sync.RWMutex
	closed bool
	ch     chan int64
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
		return false
	}
}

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
