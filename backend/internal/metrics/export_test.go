package metrics

import "time"

// SetDBTimeoutForTest troca o timeout da consulta ao banco e devolve a função que o restaura.
func SetDBTimeoutForTest(d time.Duration) (restore func()) {
	old := dbTimeout
	dbTimeout = d
	return func() { dbTimeout = old }
}
