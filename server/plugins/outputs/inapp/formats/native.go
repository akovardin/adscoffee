package formats

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"go.ads.coffee/platform/server/internal/domain/ads"
	"go.ads.coffee/platform/server/internal/domain/plugins"
)

const TypeNative = "native"

const networkCoffee = "coffee"

const formatBanner = "banner"

const formatInterstitial = "interstitial"

type Native struct {
	base string
}

type Config struct {
	Base string `json:"base"`
}

func NewNative() plugins.Provider[plugins.Format] {
	return plugins.Provider[plugins.Format]{
		Name: TypeNative,
		Factory: func(cfg map[string]any) (plugins.Format, error) {
			c, err := plugins.Decode[Config](cfg)
			if err != nil {
				return nil, err
			}

			return &Native{base: c.Base}, nil
		},
	}
}

func (b *Native) Name() string {
	return "native"
}

type NativeResponse struct {
	Description string   `json:"description"`
	Title       string   `json:"information"`
	Image       string   `json:"image"`
	Target      string   `json:"target"`
	Impressions []string `json:"impressions"`
	Clicks      []string `json:"clicks"`
	Data        string   `json:"data,omitempty"`
	Network     string   `json:"network"`
	Format      string   `json:"format,omitempty"`
	Revenue     *float64 `json:"revenue,omitempty"`
}

func (f *Native) Render(ctx context.Context, state *plugins.State) (any, error) {
	items := []NativeResponse{}

	for _, b := range state.Winners {
		click, err := f.tracker(b, state, ads.ActionClick)
		if err != nil {
			return nil, err
		}

		clicktrackers := []string{
			click,
		}

		if b.Clicktracker != "" {
			clicktrackers = append(clicktrackers, b.Clicktracker)
		}

		impression, err := f.tracker(b, state, ads.ActionImpression)
		if err != nil {
			return nil, err
		}

		impressiontrackers := []string{
			impression,
		}

		if b.Imptracker != "" {
			impressiontrackers = append(impressiontrackers, b.Imptracker)
		}

		items = append(items, NativeResponse{
			Title:       b.Title,
			Description: b.Description,
			Target:      b.Target,
			Image:       b.Media(imageStyle(b.Format)),
			Data:        b.Data,
			Network:     b.Network,
			Format:      formatOf(b.Format),
			Revenue:     revenueFor(b),

			Impressions: impressiontrackers,
			Clicks:      clicktrackers,
		})
	}

	return items, nil
}

func formatOf(format string) string {
	if format == "" {
		return formatBanner
	}

	return format
}

func imageStyle(format string) string {
	if formatOf(format) == formatInterstitial {
		return formatInterstitial
	}

	return "250x250"
}

func revenueFor(b *ads.Banner) *float64 {
	if b.Network != networkCoffee {
		return nil
	}

	revenue := float64(b.Price) / 1000

	return &revenue
}

func (f *Native) tracker(w *ads.Banner, state *plugins.State, action string) (string, error) {
	info := ads.TrackerInfo{
		Action:       action,
		BannerID:     w.ID,
		GroupID:      w.GroupID,
		CampaignID:   w.CampaignID,
		AdvertiserID: w.AdvertiserID,
		Network:      w.Network,
		UnitID:       w.UnitID(),
		Placement:    state.Placement.IDString(),
		Site:         state.Placement.Site,
		ClickID:      state.ClickID,
		RequestID:    state.RequestID,
	}

	data, err := json.Marshal(info)
	if err != nil {
		return "", err
	}

	return f.base + "/tracker/" + base64.URLEncoding.EncodeToString(data) + ".gif?revenue={revenue}", nil
}
