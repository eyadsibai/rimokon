package screensetup

import (
	"context"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/doctor"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// checkAccount is about youtube_account, which answers YouTube's question of who's watching (#152). It's offered
// once a video has waited for that.
func (s *Setup) checkAccount(ctx context.Context, name, kind string) error {
	const title, field = "youtube's accounts", "youtube_account"
	if s.TV.Value(field) == "" && s.AskedWho(s.TV) {
		account, err := s.askAccount(ctx)
		if err != nil {
			return err
		}
		if account != "" {
			if err := config.SetTVFields(kind, name, "", config.Field{Key: field, Value: account}); err != nil {
				s.add(doctor.Warn, title, err.Error(), "")
				return nil
			}
			s.TV.Set(field, account)
		}
	}
	c := doctor.YouTubeAccount(s.TV)
	c.Title = title
	s.check(c)
	return nil
}

// askAccount asks which account to choose, "" for none.
func (s *Setup) askAccount(ctx context.Context) (string, error) {
	yes, err := s.yes(ctx, "YouTube on the TV asked who's watching. Should Rimokon choose the account from now on?")
	if err != nil || !yes {
		return "", err
	}
	for {
		answer, err := s.ask(ctx, "which one (1 is the first from the left), or guest? ")
		if err != nil {
			return "", err
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if n, err := strconv.Atoi(answer); err == nil && n > 0 {
			return strconv.Itoa(n), nil
		}
		if answer == config.Guest {
			return answer, nil
		}
		s.say("type the account's number in the row, or guest")
	}
}
