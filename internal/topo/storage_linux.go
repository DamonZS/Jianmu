//go:build linux

package topo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	secretServiceName  = "org.freedesktop.secrets"
	secretServicePath  = "/org/freedesktop/secrets"
	secretServiceIface = "org.freedesktop.Secret.Service"
)

// When the Secret Service isn't reachable the sign-in stays in memory only.
type linuxStore struct {
	mem memStore
}

func openSecretStore() secretStore { return &linuxStore{} }

func (s *linuxStore) Load() ([]byte, bool, error) {
	data, ok, err := secretServiceLoad()
	if err != nil {
		return s.mem.Load()
	}
	if ok {
		_ = s.mem.Save(data)
		return data, ok, nil
	}
	return s.mem.Load()
}

func (s *linuxStore) Save(data []byte) error {
	if err := secretServiceSave(data); err != nil {
		return s.mem.Save(data)
	}
	_ = s.mem.Save(data)
	return nil
}

func (s *linuxStore) Delete() error {
	_ = s.mem.Delete()
	return secretServiceDelete()
}

type secretItem struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

func secretAttrs() map[string]string {
	return map[string]string{
		"service": "cn.toporeduce.jianmu.topo",
		"account": "auth",
	}
}

func secretSession(ctx context.Context) (*dbus.Conn, dbus.ObjectPath, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, "", err
	}
	service := conn.Object(secretServiceName, secretServicePath)
	var output dbus.Variant
	var session dbus.ObjectPath
	if err := service.CallWithContext(ctx, secretServiceIface+".OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&output, &session); err != nil {
		conn.Close()
		return nil, "", err
	}
	return conn, session, nil
}

func secretCollection(ctx context.Context, conn *dbus.Conn) (dbus.ObjectPath, error) {
	service := conn.Object(secretServiceName, secretServicePath)
	var collection, prompt dbus.ObjectPath
	if err := service.CallWithContext(ctx, secretServiceIface+".ReadAlias", 0, "default").Store(&collection); err != nil {
		return "", err
	}
	if collection != "/" {
		return collection, nil
	}
	properties := map[string]dbus.Variant{"org.freedesktop.Secret.Collection.Label": dbus.MakeVariant("Default")}
	if err := service.CallWithContext(ctx, secretServiceIface+".CreateCollection", 0, properties, "default").Store(&collection, &prompt); err != nil {
		return "", err
	}
	if prompt != "/" {
		result, err := secretPrompt(ctx, conn, prompt)
		if err != nil {
			return "", err
		}
		if err := result.Store(&collection); err != nil {
			return "", err
		}
	}
	return collection, nil
}

func secretServiceLoad() ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, session, err := secretSession(ctx)
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()
	defer conn.Object(secretServiceName, session).CallWithContext(ctx, "org.freedesktop.Secret.Session.Close", 0)
	service := conn.Object(secretServiceName, secretServicePath)
	var unlocked, locked []dbus.ObjectPath
	if err := service.CallWithContext(ctx, secretServiceIface+".SearchItems", 0, secretAttrs()).Store(&unlocked, &locked); err != nil {
		return nil, false, err
	}
	if len(unlocked) == 0 && len(locked) > 0 {
		var prompt dbus.ObjectPath
		var ready []dbus.ObjectPath
		if err := service.CallWithContext(ctx, secretServiceIface+".Unlock", 0, locked).Store(&ready, &prompt); err != nil {
			return nil, false, err
		}
		if _, err := secretPrompt(ctx, conn, prompt); err != nil {
			return nil, false, err
		}
		if err := service.CallWithContext(ctx, secretServiceIface+".SearchItems", 0, secretAttrs()).Store(&unlocked, &locked); err != nil {
			return nil, false, err
		}
	}
	if len(unlocked) == 0 {
		return nil, false, nil
	}
	var item secretItem
	if err := conn.Object(secretServiceName, unlocked[0]).CallWithContext(ctx, "org.freedesktop.Secret.Item.GetSecret", 0, session).Store(&item); err != nil {
		return nil, false, err
	}
	return item.Value, true, nil
}

func secretServiceSave(data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, session, err := secretSession(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer conn.Object(secretServiceName, session).CallWithContext(ctx, "org.freedesktop.Secret.Session.Close", 0)
	collection, err := secretCollection(ctx, conn)
	if err != nil {
		return err
	}
	properties := map[string]dbus.Variant{
		"org.freedesktop.Secret.Item.Label":      dbus.MakeVariant("Jianmu import auth"),
		"org.freedesktop.Secret.Item.Attributes": dbus.MakeVariant(secretAttrs()),
	}
	secret := secretItem{Session: session, Parameters: []byte{}, Value: data, ContentType: "text/plain; charset=utf8"}
	var item, prompt dbus.ObjectPath
	if err := conn.Object(secretServiceName, collection).CallWithContext(ctx, "org.freedesktop.Secret.Collection.CreateItem", 0, properties, secret, true).Store(&item, &prompt); err != nil {
		return err
	}
	_, err = secretPrompt(ctx, conn, prompt)
	return err
}

func secretServiceDelete() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	service := conn.Object(secretServiceName, secretServicePath)
	var unlocked, locked []dbus.ObjectPath
	if err := service.CallWithContext(ctx, secretServiceIface+".SearchItems", 0, secretAttrs()).Store(&unlocked, &locked); err != nil {
		return err
	}
	for _, path := range append(unlocked, locked...) {
		var prompt dbus.ObjectPath
		if err := conn.Object(secretServiceName, path).CallWithContext(ctx, "org.freedesktop.Secret.Item.Delete", 0).Store(&prompt); err != nil {
			return err
		}
		if _, err := secretPrompt(ctx, conn, prompt); err != nil {
			return err
		}
	}
	return nil
}

func secretPrompt(ctx context.Context, conn *dbus.Conn, path dbus.ObjectPath) (dbus.Variant, error) {
	if path == "/" {
		return dbus.Variant{}, nil
	}
	const iface = "org.freedesktop.Secret.Prompt"
	match := []dbus.MatchOption{
		dbus.WithMatchSender(secretServiceName),
		dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(iface),
		dbus.WithMatchMember("Completed"),
	}
	if err := conn.AddMatchSignalContext(ctx, match...); err != nil {
		return dbus.Variant{}, err
	}
	defer conn.RemoveMatchSignalContext(ctx, match...)
	signals := make(chan *dbus.Signal, 1)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)
	object := conn.Object(secretServiceName, path)
	if err := object.CallWithContext(ctx, iface+".Prompt", 0, "").Err; err != nil {
		return dbus.Variant{}, err
	}
	for {
		select {
		case signal, ok := <-signals:
			if !ok {
				return dbus.Variant{}, errors.New("topo: Secret Service connection closed")
			}
			if signal.Path != path || signal.Name != iface+".Completed" {
				continue
			}
			var dismissed bool
			var result dbus.Variant
			if err := dbus.Store(signal.Body, &dismissed, &result); err != nil {
				return dbus.Variant{}, err
			}
			if dismissed {
				return dbus.Variant{}, fmt.Errorf("topo: Secret Service prompt dismissed")
			}
			return result, nil
		case <-ctx.Done():
			cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			object.CallWithContext(cleanup, iface+".Dismiss", 0)
			return dbus.Variant{}, ctx.Err()
		}
	}
}
