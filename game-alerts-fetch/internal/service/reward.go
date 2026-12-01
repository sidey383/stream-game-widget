package service

import (
	"context"
	"fmt"

	"github.com/Its-donkey/kappopher/helix"

	"github.com/game-alerts/external-trigger/internal/model"
)

// GetChannelRewards возвращает список наград за баллы канала Twitch,
// доступных для использования в качестве источника биндинга.
func (provider *SubscriptionProvider) GetChannelRewards(ctx context.Context, twitchChannelID string) ([]model.Reward, error) {
	resp, err := provider.client.GetCustomReward(ctx, &helix.GetCustomRewardParams{
		BroadcasterID: twitchChannelID,
	})
	if err != nil {
		return nil, fmt.Errorf("get custom rewards: %w", err)
	}

	rewards := make([]model.Reward, 0, len(resp.Data))
	for _, r := range resp.Data {
		rewards = append(rewards, model.Reward{
			ID:    r.ID,
			Title: r.Title,
			Cost:  r.Cost,
		})
	}

	return rewards, nil
}
