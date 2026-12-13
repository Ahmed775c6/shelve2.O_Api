package api

import "embed"

//go:embed usage_next/out/*.html usage_next/out/*.ico usage_next/out/*.svg usage_next/out/*.txt usage_next/out/_next
var UsageFiles embed.FS
