package analytics

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"go.ads.coffee/platform/pkg/kafkapool"
	"go.ads.coffee/platform/pkg/telemetry"
	"go.ads.coffee/platform/server/internal/domain/ads"
	"go.ads.coffee/platform/server/internal/domain/plugins"
)

type Analytics struct {
	tel      *telemetry.Telemetry
	producer *kafkapool.Producer
	logger   *zap.Logger
}

func New(logger *zap.Logger, pool *kafkapool.Pool, tel *telemetry.Telemetry) (*Analytics, error) {
	if err := tel.Register(actions, money); err != nil {
		return nil, err
	}

	kfk, err := pool.GetPool("main")
	if err != nil {
		return nil, fmt.Errorf("kafka pool error: %w", err)
	}

	producer, err := kafkapool.NewProducer(kfk)
	if err != nil {
		return nil, fmt.Errorf("kafka producer error: %w", err)
	}

	return &Analytics{
		tel:      tel,
		producer: producer,
		logger:   logger,
	}, nil
}

func (r *Analytics) Log(ctx context.Context, name string, event ads.Event) error {
	actions.WithLabelValues(
		name,
	).Inc()

	data, err := event.JSON()
	if err != nil {
		return err
	}
	// write to kafka
	r.producer.SendAsync(
		context.WithoutCancel(ctx),
		name,
		data,
	)

	r.logger.Info("write to analytics", zap.Any("event", event))

	return nil
}

func (r *Analytics) LogRequest(ctx context.Context, state *plugins.State) error {
	return r.Log(
		ctx,
		ads.ActionRequest,
		ads.Event{
			RequestID: state.RequestID,
			Timestamp: time.Now().UTC().Unix(),
			Action:    ads.ActionRequest,
			Placement: state.Placement.IDString(),
			Site:      state.Placement.Site,
			GAID:      "",
			OAID:      "",
			// Country:   rc.Request.Country(),
			// Region:    rc.Request.Region(),
			// City:      rc.Request.City(),
			// Network:   rc.Network,
			// Make: rc.Request.Make(),
		},
	)
}

func (r *Analytics) LogResponse(ctx context.Context, w *ads.Banner, state *plugins.State) error {
	return r.Log(
		ctx,
		ads.ActionResponse,
		ads.Event{
			RequestID: state.RequestID,
			ClickID:   state.ClickID,
			Timestamp: time.Now().Unix(),
			Action:    ads.ActionResponse,

			BannerID:     w.ID,
			GroupID:      w.GroupID,
			CampaignID:   w.CampaignID,
			AdvertiserID: w.AdvertiserID,
			Network:      w.Network,
			UnitID:       w.UnitID(),
			Placement:    state.Placement.IDString(),
			Site:         state.Placement.Site,

			GAID: "",
			OAID: "",
			// Country: rc.Request.Country(),
			// Region:  rc.Request.Region(),
			// City:    rc.Request.City(),
			// Network:   rc.Network,
			Revenue: float64(w.Price),
		},
	)
}

func (r *Analytics) LogWin(ctx context.Context, data ads.TrackerInfo) error {
	data.Action = ads.ActionWin
	return r.Log(ctx, ads.ActionWin, ads.Event(data))
}

func (r *Analytics) LogConversion(ctx context.Context, data ads.TrackerInfo) error {
	data.Action = ads.ActionConversion
	return r.Log(ctx, ads.ActionConversion, ads.Event(data))
}

func (r *Analytics) LogImpression(ctx context.Context, data ads.TrackerInfo) error {
	money.WithLabelValues(
		ads.ActionImpression,
	).Add(data.Revenue)

	data.Action = ads.ActionImpression
	return r.Log(ctx, ads.ActionImpression, ads.Event(data))
}

func (r *Analytics) LogClick(ctx context.Context, data ads.TrackerInfo) error {
	data.Action = ads.ActionClick
	return r.Log(ctx, ads.ActionClick, ads.Event(data))
}
