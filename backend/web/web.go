// Package web встраивает собранный фронтенд (backend/web/dist)
// в бинарник: панель — один исполняемый файл + config.json.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
