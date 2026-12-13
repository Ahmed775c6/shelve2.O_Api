package controllers

import (
	"context"
	"net/http"
	"runtime"
	"time"
)

func (a *API) recordServerDailySnapshot(ctx context.Context, observedAt time.Time) error {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	stats := a.db.Stat()
	var databaseSize int64
	if err := a.db.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&databaseSize); err != nil {
		return err
	}
	_, err := a.db.Exec(ctx, `
		INSERT INTO admin_server_daily(
			usage_day,peak_memory_bytes,peak_goroutines,peak_database_connections,peak_database_size_bytes,peak_uptime_seconds,last_observed_at
		) VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(usage_day) DO UPDATE SET
			peak_memory_bytes=GREATEST(admin_server_daily.peak_memory_bytes,EXCLUDED.peak_memory_bytes),
			peak_goroutines=GREATEST(admin_server_daily.peak_goroutines,EXCLUDED.peak_goroutines),
			peak_database_connections=GREATEST(admin_server_daily.peak_database_connections,EXCLUDED.peak_database_connections),
			peak_database_size_bytes=GREATEST(admin_server_daily.peak_database_size_bytes,EXCLUDED.peak_database_size_bytes),
			peak_uptime_seconds=GREATEST(admin_server_daily.peak_uptime_seconds,EXCLUDED.peak_uptime_seconds),
			last_observed_at=EXCLUDED.last_observed_at`,
		observedAt.UTC(), int64(memory.Alloc), int64(runtime.NumGoroutine()),
		int64(stats.TotalConns()), databaseSize, int64(time.Since(a.startedAt).Seconds()), observedAt.UTC())
	return err
}

func (a *API) adminDashboard(w http.ResponseWriter, r *http.Request) {
	var users, books, publicBooks, unresolvedErrors, requests24h, databaseSizeBytes int64
	ctx := r.Context()
	if err := a.recordServerDailySnapshot(ctx, time.Now().UTC()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not record server health")
		return
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard statistics")
		return
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM records WHERE collection='books' AND deleted_at IS NULL`).Scan(&books); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard statistics")
		return
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM shelf_public_books`).Scan(&publicBooks); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard statistics")
		return
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM error_reports WHERE resolved_at IS NULL`).Scan(&unresolvedErrors); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard statistics")
		return
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM request_logs WHERE created_at>NOW()-INTERVAL '24 hours'`).Scan(&requests24h); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard statistics")
		return
	}
	if err := a.db.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&databaseSizeBytes); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load database size")
		return
	}
	stats := a.db.Stat()
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	userTrend, err := a.adminDailyCounts(ctx, `SELECT TO_CHAR(series.day,'YYYY-MM-DD'),COUNT(u.id)
		FROM generate_series(CURRENT_DATE-INTERVAL '6 days',CURRENT_DATE,INTERVAL '1 day') AS series(day)
		LEFT JOIN users u ON u.created_at::date=series.day::date GROUP BY series.day ORDER BY series.day`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard charts")
		return
	}
	requestTrend, err := a.adminDailyCounts(ctx, `SELECT TO_CHAR(series.day,'YYYY-MM-DD'),COUNT(l.id)
		FROM generate_series(CURRENT_DATE-INTERVAL '6 days',CURRENT_DATE,INTERVAL '1 day') AS series(day)
		LEFT JOIN request_logs l ON l.created_at::date=series.day::date GROUP BY series.day ORDER BY series.day`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard charts")
		return
	}
	platforms, err := a.adminPlatformCounts(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load dashboard charts")
		return
	}
	requestsByActor, err := a.adminCountBreakdown(ctx,
		`SELECT actor_type,COUNT(*) FROM request_logs WHERE created_at>NOW()-INTERVAL '30 days' GROUP BY actor_type ORDER BY COUNT(*) DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load request analytics")
		return
	}
	responseStatuses, err := a.adminCountBreakdown(ctx,
		`SELECT CASE WHEN status<300 THEN '2xx' WHEN status<400 THEN '3xx' WHEN status<500 THEN '4xx' ELSE '5xx' END,COUNT(*)
		 FROM request_logs WHERE created_at>NOW()-INTERVAL '30 days'
		 GROUP BY CASE WHEN status<300 THEN '2xx' WHEN status<400 THEN '3xx' WHEN status<500 THEN '4xx' ELSE '5xx' END
		 ORDER BY 1`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load request analytics")
		return
	}
	usersByCountry, err := a.adminCountBreakdown(ctx, `
		SELECT COALESCE(NULLIF(BTRIM(country),''),'Not provided'),COUNT(*)
		FROM users GROUP BY 1 ORDER BY COUNT(*) DESC,1 LIMIT 12`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load country analytics")
		return
	}
	usersByAge, err := a.adminCountBreakdown(ctx, `
		SELECT CASE
			WHEN age IS NULL THEN 'Not provided'
			WHEN age<18 THEN 'Under 18'
			WHEN age<25 THEN '18–24'
			WHEN age<35 THEN '25–34'
			WHEN age<45 THEN '35–44'
			WHEN age<55 THEN '45–54'
			ELSE '55+'
		END,COUNT(*) FROM users
		GROUP BY 1
		ORDER BY CASE WHEN MIN(age) IS NULL THEN 99 ELSE MIN(age) END`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load age analytics")
		return
	}
	usersByGender, err := a.adminCountBreakdown(ctx, `
		SELECT CASE WHEN NULLIF(BTRIM(gender),'') IS NULL THEN 'Not provided' ELSE BTRIM(gender) END,COUNT(*)
		FROM users GROUP BY 1 ORDER BY COUNT(*) DESC,1`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load gender analytics")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"health": map[string]any{
			"status": "ok", "uptimeSeconds": int64(time.Since(a.startedAt).Seconds()),
			"database": "connected", "databaseSizeBytes": databaseSizeBytes, "databaseConnections": stats.TotalConns(),
			"databaseIdleConnections": stats.IdleConns(), "goroutines": runtime.NumGoroutine(),
			"memoryBytes": memory.Alloc, "checkedAt": time.Now().UTC(),
			"platform": runtimePlatform(), "goVersion": runtime.Version(),
		},
		"counts": map[string]int64{
			"users": users, "books": books, "publicBooks": publicBooks,
			"unresolvedErrors": unresolvedErrors, "requests24h": requests24h,
		},
		"charts": map[string]any{
			"usersByDay": userTrend, "requestsByDay": requestTrend, "platforms": platforms,
			"requestsByActor": requestsByActor, "responseStatuses": responseStatuses,
			"usersByCountry": usersByCountry, "usersByAge": usersByAge, "usersByGender": usersByGender,
		},
	})
}

func (a *API) adminCountBreakdown(ctx context.Context, query string) ([]map[string]any, error) {
	rows, err := a.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var label string
		var count int64
		if err := rows.Scan(&label, &count); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"label": label, "count": count})
	}
	return items, rows.Err()
}

func (a *API) adminDailyCounts(ctx context.Context, query string) ([]map[string]any, error) {
	rows, err := a.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0, 7)
	for rows.Next() {
		var date string
		var count int64
		if err := rows.Scan(&date, &count); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"date": date, "count": count})
	}
	return items, rows.Err()
}

func (a *API) adminPlatformCounts(ctx context.Context) ([]map[string]any, error) {
	rows, err := a.db.Query(ctx, `SELECT platform,COUNT(*) FROM users GROUP BY platform ORDER BY COUNT(*) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var platform string
		var count int64
		if err := rows.Scan(&platform, &count); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"platform": platform, "count": count})
	}
	return items, rows.Err()
}
