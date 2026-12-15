package qbt

import "encoding/json"

// UnmarshalJSON retains the scalar limit fields for existing callers while
// also recording which local limits were actually present in the payload.
func (t *TorrentResponse) UnmarshalJSON(data []byte) error {
	type torrentResponse TorrentResponse
	response := struct {
		*torrentResponse
		Ratio               *float64 `json:"ratio_limit"`
		SeedingTime         *int     `json:"seeding_time_limit"`
		InactiveSeedingTime *int     `json:"inactive_seeding_time_limit"`
	}{torrentResponse: (*torrentResponse)(t)}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}

	t.ShareLimits = TorrentShareLimits{
		Ratio:               response.Ratio,
		SeedingTime:         response.SeedingTime,
		InactiveSeedingTime: response.InactiveSeedingTime,
	}
	if t.ShareLimits.Ratio != nil {
		t.RatioLimit = *t.ShareLimits.Ratio
	}
	if t.ShareLimits.SeedingTime != nil {
		t.SeedingTimeLimit = *t.ShareLimits.SeedingTime
	}
	if t.ShareLimits.InactiveSeedingTime != nil {
		t.InactiveSeedingTimeLimit = *t.ShareLimits.InactiveSeedingTime
	}
	return nil
}
