package mtproto_test

import (
	"context"
	"fmt"
	"time"

	"github.com/gotd/td/telegram"

	"github.com/notrodans/noxrail/telegram/mtproto"
	"github.com/notrodans/noxrail/telegram/mtproto/session"
)

func ExampleNew() {
	// Supply application-owned credentials and an authorized session.
	appID, appHash := 1, "application-hash"
	store, err := session.NewFile(".session/account.json")
	if err != nil {
		fmt.Println(err)
		return
	}
	client, err := mtproto.New(appID, appHash, telegram.Options{SessionStorage: store})
	if err != nil {
		fmt.Println(err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err = client.Run(ctx, func(ctx context.Context) error {
		user, err := client.Self(ctx)
		if err != nil {
			return err
		}
		fmt.Println(user.ID)
		return nil
	})
	if err != nil {
		fmt.Println(err)
	}
}
