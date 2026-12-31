package state

import (
	"fmt"
	"strconv"
	"strings"

	activityrec "github.com/gtsteffaniak/filebrowser/backend/internal/activity"
	activitydb "github.com/gtsteffaniak/filebrowser/backend/internal/database/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// InitActivityRecorder starts the global activity recorder using the SQL store.
func InitActivityRecorder(cfg settings.Database) {
	if sqlDb == nil {
		return
	}
	activityrec.Initialize(sqlDb, cfg)
}

// StopActivityRecorder flushes pending activity and stops the recorder.
func StopActivityRecorder() {
	activityrec.Stop()
}

// RecordActivity appends a pre-built audit entry to the activity buffer.
// Handlers should prefer activity.RecordDownload and other activity.Record* helpers
// that enrich entries from HTTP context; use this only when the entry is already complete.
func RecordActivity(entry activitydb.Entry) {
	activityrec.Record(entry)
}

// ListActivity returns paginated activity rows with total count.
func ListActivity(filter activitydb.QueryFilter) ([]activitydb.FrontendEntry, int, error) {
	if sqlDb == nil {
		return nil, 0, fmt.Errorf("sql store not initialized")
	}
	total, err := sqlDb.CountActivity(filter)
	if err != nil {
		return nil, 0, err
	}
	rows, err := sqlDb.ListActivity(filter)
	if err != nil {
		return nil, 0, err
	}
	names := make(map[uint64]string)
	items := make([]activitydb.FrontendEntry, 0, len(rows))
	for _, row := range rows {
		username, ok := names[row.UserID]
		if !ok {
			username = activityActorUsername(row.Entry, row.ActorUsername)
			names[row.UserID] = username
		}
		if target := row.Details.TargetUsername; strings.Contains(target, "@") {
			if u, err := GetUserByUsername(target); err == nil {
				row.Details.TargetUsername = u.AccountName()
			} else {
				row.Details.TargetUsername = strings.SplitN(target, "@", 2)[0]
			}
		}
		items = append(items, row.PrepForFrontend(username))
	}
	return items, total, nil
}

func activityActorUsername(row activitydb.Entry, joinedUsername string) string {
	if row.UserID == 0 {
		return users.AnonymousUserName
	}
	if u, err := GetUserByID(row.UserID); err == nil {
		return u.AccountName()
	}
	if joinedUsername != "" {
		return (users.User{FrontendUser: users.FrontendUser{Username: joinedUsername}}).AccountName()
	}
	return strconv.FormatUint(row.UserID, 10)
}

// ListActivityStats returns aggregated activity buckets for charts.
func ListActivityStats(filter activitydb.QueryFilter) ([]activitydb.StatsBucket, error) {
	if sqlDb == nil {
		return nil, fmt.Errorf("sql store not initialized")
	}
	return sqlDb.ListActivityStats(filter)
}
