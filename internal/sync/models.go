package sync

type Result struct {
	Scanned       int    `json:"scanned"`
	Synced        int    `json:"synced"`
	Imported      int    `json:"imported"`
	Known         int    `json:"known"`
	Skipped       int    `json:"skipped"`
	Missing       int    `json:"missing"`
	NextPageToken string `json:"nextPageToken"`
	Done          bool   `json:"done"`
}
