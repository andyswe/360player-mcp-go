// Command 360player-mcp is a read-only MCP server (stdio transport) for
// 360Player (https://app.360player.com), the club platform of many sports
// teams. It logs in as a parent with username and password and fetches the
// family's matches, practices and invitations live from the web app's internal
// API; nothing is stored on disk.
//
// Settings come from the environment (or flags):
//
//	360PLAYER_USERNAME  e-mail of the 360Player account (required)
//	360PLAYER_PASSWORD  its password (required)
//	360PLAYER_TIMEZONE  time zone of the output, default Europe/Stockholm
//	360PLAYER_APP_URL   web app URL, default https://app.360player.com
//
// The names start with a digit, so a POSIX shell can't export them; MCP clients
// (env maps) and env(1) can set them.
//
// stdout carries the MCP protocol; logs go to stderr.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the time zone must resolve even where the OS has no zone database

	"github.com/andyswe/360player-mcp-go/internal/player360"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// version is set at build time by scripts/build.sh.
var version = "dev"

const (
	exitConfig = 1
	exitLogin  = 4
	exitAPI    = 5
)

func env(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

func main() {
	username := flag.String("username", env("360PLAYER_USERNAME"), "account e-mail (env 360PLAYER_USERNAME)")
	tz := flag.String("timezone", env("360PLAYER_TIMEZONE"), "time zone for output (env 360PLAYER_TIMEZONE, default Europe/Stockholm)")
	appURL := flag.String("app-url", env("360PLAYER_APP_URL"), "web app URL (env 360PLAYER_APP_URL, default "+player360.DefaultAppURL+")")
	cacheTTL := flag.Duration("cache-ttl", 5*time.Minute, "how long answers are reused within one session")
	showVersion := flag.Bool("version", false, "print the version and exit")
	check := flag.String("check", "", "log in, run one tool (get_invitations, list_family, list_events, get_event), print JSON and exit")
	checkArgs := flag.String("args", "{}", "JSON arguments for -check, e.g. '{\"person\":\"Kim\"}'")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: %s [options]\n\nRead-only MCP server (stdio) for 360Player. "+
			"Started by an MCP client, not by hand.\nThe password is read from 360PLAYER_PASSWORD only.\n\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if *tz == "" {
		*tz = "Europe/Stockholm"
	}
	if *appURL == "" {
		*appURL = player360.DefaultAppURL
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	log.Info("360player-mcp starting", "version", version)
	password := env("360PLAYER_PASSWORD")
	if *username == "" || password == "" {
		log.Error("360PLAYER_USERNAME and 360PLAYER_PASSWORD must be set")
		os.Exit(exitConfig)
	}
	loc, err := time.LoadLocation(*tz)
	if err != nil {
		log.Error("invalid time zone", "timezone", *tz, "err", err)
		os.Exit(exitConfig)
	}

	api := player360.New(*username, password)
	api.AppURL = *appURL
	api.TimeZone = loc.String()
	api.HTTP = &http.Client{Timeout: 30 * time.Second}
	s := &server{api: api, loc: loc, now: time.Now, ttl: *cacheTTL}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *check != "" {
		os.Exit(runCheck(ctx, log, s, *check, *checkArgs))
	}
	// Log in lazily on the first tool call, so a short outage at startup doesn't
	// break the client's session; a wrong password shows up as a tool error.
	if err := newServer(log, s).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Error("MCP session ended with error", "err", err)
		os.Exit(1)
	}
	log.Info("MCP session ended")
}

func runCheck(ctx context.Context, log *slog.Logger, s *server, tool, args string) int {
	if err := s.api.Login(ctx); err != nil {
		log.Error("login failed", "err", err)
		if errors.Is(err, player360.ErrAuth) {
			return exitLogin
		}
		return exitAPI
	}
	log.Info("login ok")
	var out any
	var err error
	switch tool {
	case "get_invitations":
		out, err = runWith(ctx, args, s.getInvitations)
	case "list_family":
		out, err = runWith(ctx, args, s.listFamily)
	case "list_events":
		out, err = runWith(ctx, args, s.listEvents)
	case "get_event":
		out, err = runWith(ctx, args, s.getEvent)
	default:
		log.Error("unknown tool for -check", "tool", tool)
		return exitConfig
	}
	if err != nil {
		log.Error("tool failed", "tool", tool, "err", err)
		return exitAPI
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
	return 0
}

// runWith decodes JSON arguments into the tool's input type and calls it.
func runWith[In, Out any](ctx context.Context, args string, h func(context.Context, In) (Out, error)) (any, error) {
	var in In
	if err := json.Unmarshal([]byte(args), &in); err != nil {
		return nil, fmt.Errorf("-args: %w", err)
	}
	return h(ctx, in)
}
