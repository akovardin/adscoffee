package ads

import "encoding/json"

type Event struct {
	Timestamp    int64   `json:"timestamp"`
	Action       string  `json:"action"`
	RequestID    string  `json:"request_id"`
	ClickID      string  `json:"click_id"`
	BannerID     uint    `json:"banner_id"`
	GroupID      string  `json:"group_id"`
	CampaignID   string  `json:"campaign_id"`
	AdvertiserID string  `json:"advertiser_id"`
	GAID         string  `json:"gaid"`
	OAID         string  `json:"oaid"`
	Bundle       string  `json:"bundle"`
	City         string  `json:"city"`
	Country      string  `json:"country"`
	Region       string  `json:"region"`
	Revenue      float64 `json:"revenue"`
	Network      string  `json:"network"`
	UnitID       uint    `json:"unit_id"`
	Placement    string  `json:"placement"`
	Site         string  `json:"site"`
	Size         string  `json:"size"`
	Make         string  `json:"make"`
}

func (e Event) JSON() ([]byte, error) {
	data, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}

	return data, nil
}
