package controllers

import (
	"context"
	"log"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

type statusRecorder struct {
	http.ResponseWriter
	status       int
	bytesWritten int64
}

func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	written, err := w.ResponseWriter.Write(body)
	w.bytesWritten += int64(written)
	return written, err
}

func (a *API) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		if a.db == nil {
			return
		}
		actorType, actorID := "anonymous", ""
		if authorization := r.Header.Get("Authorization"); strings.HasPrefix(authorization, "Bearer ") {
			token := strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
			if claims, err := verifyAdminToken(token, a.cfg.jwtSecret, time.Now().UTC()); err == nil {
				actorType, actorID = "admin", claims.AdminName
			} else if userID, err := verifyToken(token, a.cfg.jwtSecret, time.Now().UTC()); err == nil {
				actorType, actorID = "user", userID
			}
		}
		sourceIP := requestSourceIP(r.RemoteAddr)
		requestBytes := r.ContentLength
		if requestBytes < 0 {
			requestBytes = 0
		}
		duration := time.Since(started).Milliseconds()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := a.db.Exec(ctx,
			`INSERT INTO request_logs(method,path,status,duration_ms,created_at,actor_type,actor_id,source_ip,user_agent,request_bytes,response_bytes)
			 VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::inet,$9,$10,$11)`,
			r.Method, r.URL.Path, status, duration, started.UTC(), actorType, actorID,
			sourceIP, requestUserAgent(r), requestBytes, recorder.bytesWritten); err != nil {
			log.Printf("request telemetry write failed: %v", err)
			return
		}
		success, redirects, clientErrors, serverErrors := int64(0), int64(0), int64(0), int64(0)
		switch {
		case status >= 200 && status < 300:
			success = 1
		case status >= 300 && status < 400:
			redirects = 1
		case status >= 400 && status < 500:
			clientErrors = 1
		case status >= 500:
			serverErrors = 1
		}
		newUsers := int64(0)
		if r.URL.Path == "/api/auth/signup" && status == http.StatusCreated {
			newUsers = 1
		}
		if _, err := a.db.Exec(ctx, `
			INSERT INTO request_daily_usage(
				usage_day,request_count,success_count,redirect_count,client_error_count,server_error_count,new_user_count,total_duration_ms,max_duration_ms
			)
			VALUES($1,1,$2,$3,$4,$5,$6,$7,$7)
			ON CONFLICT(usage_day) DO UPDATE SET
				request_count=request_daily_usage.request_count+1,
				success_count=request_daily_usage.success_count+EXCLUDED.success_count,
				redirect_count=request_daily_usage.redirect_count+EXCLUDED.redirect_count,
				client_error_count=request_daily_usage.client_error_count+EXCLUDED.client_error_count,
				server_error_count=request_daily_usage.server_error_count+EXCLUDED.server_error_count,
				new_user_count=request_daily_usage.new_user_count+EXCLUDED.new_user_count,
				total_duration_ms=request_daily_usage.total_duration_ms+EXCLUDED.total_duration_ms,
				max_duration_ms=GREATEST(request_daily_usage.max_duration_ms,EXCLUDED.max_duration_ms)`,
			started.UTC(), success, redirects, clientErrors, serverErrors, newUsers, duration); err != nil {
			log.Printf("daily request telemetry write failed: %v", err)
		}
		sequence := atomic.AddUint64(&a.requestSeq, 1)
		if sequence == 1 || sequence%100 == 0 {
			if err := a.recordServerDailySnapshot(ctx, started); err != nil {
				log.Printf("daily server telemetry write failed: %v", err)
			}
			if _, err := a.db.Exec(ctx, `DELETE FROM request_logs WHERE created_at<NOW()-INTERVAL '30 days'`); err != nil {
				log.Printf("request telemetry retention cleanup failed: %v", err)
			}
		}
	})
}

func requestSourceIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	if parsed := net.ParseIP(host); parsed != nil {
		return parsed.String()
	}
	return ""
}

func runtimePlatform() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

func requestUserAgent(r *http.Request) string {
	userAgent := r.UserAgent()
	if len(userAgent) > 512 {
		return userAgent[:512]
	}
	return userAgent
}
