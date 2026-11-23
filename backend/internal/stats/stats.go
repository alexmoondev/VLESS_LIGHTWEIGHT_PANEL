// Package stats собирает метрики локальной системы (Standalone-режим):
// CPU, RAM, swap и сетевой ввод/вывод.
package stats

import (
	"context"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

const (
	interval     = 2 * time.Second
	historyLimit = 90 // 90 точек по 2 с = 3 минуты графика
)

// Sample — одна точка измерений.
type Sample struct {
	Time        int64   `json:"time"` // unix ms
	CPU         float64 `json:"cpu"`  // % загрузки
	MemUsed     uint64  `json:"mem_used"`
	MemTotal    uint64  `json:"mem_total"`
	MemPercent  float64 `json:"mem_percent"`
	SwapUsed    uint64  `json:"swap_used"`
	SwapTotal   uint64  `json:"swap_total"`
	SwapPercent float64 `json:"swap_percent"`
	RxRate      float64 `json:"rx_rate"` // байт/с
	TxRate      float64 `json:"tx_rate"` // байт/с
}

// Snapshot — ответ API /api/stats/system.
type Snapshot struct {
	Current  Sample   `json:"current"`
	History  []Sample `json:"history"`
	CPUModel string   `json:"cpu_model"`
	CPUCores int      `json:"cpu_cores"`
	Hostname string   `json:"hostname"`
	OSName   string   `json:"os_name"`
	TotalRx  uint64   `json:"total_rx"`
	TotalTx  uint64   `json:"total_tx"`
}

// Collector периодически опрашивает систему и хранит историю измерений.
type Collector struct {
	mu      sync.RWMutex
	current Sample
	history []Sample
	cpuInfo []cpu.InfoStat
	hostInf *host.InfoStat
	lastRx  uint64
	lastTx  uint64
	lastNet bool
}

func NewCollector() *Collector {
	c := &Collector{history: make([]Sample, 0, historyLimit)}
	c.hostInf, _ = host.Info()
	c.cpuInfo, _ = cpu.Info()
	c.collect() // первая точка сразу
	return c
}

// Run запускает фоновый опрос до отмены контекста.
func (c *Collector) Run(ctx context.Context) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.collect()
		}
	}
}

func (c *Collector) collect() {
	pct, _ := cpu.Percent(0, false)
	vm, _ := mem.VirtualMemory()
	sm, _ := mem.SwapMemory()
	ios, _ := net.IOCounters(false)

	s := Sample{Time: time.Now().UnixMilli()}
	if vm != nil {
		s.MemUsed, s.MemTotal, s.MemPercent = vm.Used, vm.Total, vm.UsedPercent
	}
	if sm != nil {
		s.SwapUsed, s.SwapTotal, s.SwapPercent = sm.Used, sm.Total, sm.UsedPercent
	}
	if len(pct) > 0 {
		s.CPU = pct[0]
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.lastNet && len(ios) > 0 {
		dt := interval.Seconds()
		s.RxRate = float64(ios[0].BytesRecv-c.lastRx) / dt
		s.TxRate = float64(ios[0].BytesSent-c.lastTx) / dt
	}
	if len(ios) > 0 {
		c.lastRx, c.lastTx, c.lastNet = ios[0].BytesRecv, ios[0].BytesSent, true
	}

	c.current = s
	c.history = append(c.history, s)
	if len(c.history) > historyLimit {
		c.history = c.history[len(c.history)-historyLimit:]
	}
}

// Snapshot возвращает текущие значения, историю и сведения о системе.
func (c *Collector) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	hist := make([]Sample, len(c.history))
	copy(hist, c.history)

	s := Snapshot{Current: c.current, History: hist, TotalRx: c.lastRx, TotalTx: c.lastTx}
	if c.hostInf != nil {
		s.Hostname, s.OSName = c.hostInf.Hostname, c.hostInf.Platform
	}
	if len(c.cpuInfo) > 0 {
		s.CPUModel, s.CPUCores = c.cpuInfo[0].ModelName, int(c.cpuInfo[0].Cores)
	}
	return s
}
