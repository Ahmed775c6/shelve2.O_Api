package controllers

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"regexp"
	"sync"
	"time"
)

const (
	maxUpload               = 20 << 20
	maxErrorReportMessage   = 4000
	maxErrorReportScreen    = 64
	tokenIssuer             = "shelve-api"
	tokenLifetime           = 24 * time.Hour
	rememberedTokenLifetime = 30 * 24 * time.Hour
	legacyTokenLifetime     = 2 * time.Hour
	adminTokenLifetime      = 12 * time.Hour
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
var archiveIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

var apiResources = map[string]string{
	"books": "books", "notes": "notes", "writings": "writings",
	"reading-plans": "readingPlans", "reading-sessions": "readingSessions",
	"writing-sessions": "writingSessions",
}

var syncResources = map[string]string{
	"books": "books", "writings": "writings", "readingPlans": "readingPlans",
	"readingSessions": "readingSessions", "writingSessions": "writingSessions",
	"notes": "notes", "progress": "progress",
}

var syncResourceOrder = []string{
	"books", "progress", "notes", "readingSessions", "readingPlans",
	"writings", "writingSessions",
}

type API struct {
	db         *pgxpool.Pool
	cfg        config
	httpClient *http.Client
	rateMu     sync.Mutex
	rate       map[string][]time.Time
	startedAt  time.Time
	requestSeq uint64
}

type contextKey string

const userContextKey contextKey = "userID"
