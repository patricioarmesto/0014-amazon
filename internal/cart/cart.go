// Package cart guarda el carrito en Redis.
//
// Por qué Redis y no Postgres: el carrito cambia a cada click, la mayoría se
// abandona y perderlo es una molestia, no una pérdida de plata. Con un TTL los
// abandonados se borran solos, sin un proceso de limpieza.
//
// Guarda cantidades y NO precios. Un precio copiado acá quedaría congelado y
// podríamos mostrar (o peor, cobrar) uno que ya no existe. El precio se lee de
// Postgres al mostrar el carrito y otra vez al cobrar. Por lo mismo, tener algo
// en el carrito no reserva stock: eso se decide en el checkout.
package cart

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/patricioarmesto/0014-amazon/internal/catalog"
)

var (
	ErrTooMany   = fmt.Errorf("el máximo es %d unidades por oferta", catalog.MaxQuantity)
	ErrNotInCart = errors.New("esa oferta no está en el carrito")
)

// El usuario es fijo: no hay login. Con usuarios reales la clave sería cart:<id>.
const key = "cart:demo"

type Cart struct {
	Redis *redis.Client
	TTL   time.Duration
}

// Items devuelve offer_id -> cantidad. Si el carrito venció, Redis ya borró la
// clave y esto devuelve un mapa vacío: "vencido" y "vacío" son lo mismo.
func (c *Cart) Items(ctx context.Context) (map[string]int, error) {
	raw, err := c.Redis.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	items := make(map[string]int, len(raw))
	for id, value := range raw {
		if items[id], err = strconv.Atoi(value); err != nil {
			return nil, fmt.Errorf("cantidad inválida en %s: %w", key, err)
		}
	}
	return items, nil
}

// Remaining dice cuánto falta para que venza. Es 0 si no hay carrito.
func (c *Cart) Remaining(ctx context.Context) (time.Duration, error) {
	ttl, err := c.Redis.TTL(ctx, key).Result()
	return max(ttl, 0), err // Redis usa valores negativos para "no existe"
}

// write ejecuta un cambio y renueva el TTL en la misma transacción de Redis
// (MULTI). Si fueran dos comandos sueltos y el proceso muriera en el medio, el
// carrito quedaría sin vencimiento para siempre. Cada cambio renueva el plazo:
// vence por abandono, no por antigüedad.
func (c *Cart) write(ctx context.Context, change func(redis.Pipeliner)) error {
	_, err := c.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		change(p)
		p.Expire(ctx, key, c.TTL)
		return nil
	})
	return err
}

// Add suma. HINCRBY es atómico: dos clicks simultáneos en "agregar" suman 2. Con
// leer, sumar y escribir, los dos leerían lo mismo y se perdería uno.
func (c *Cart) Add(ctx context.Context, offerID string, quantity int) error {
	var total *redis.IntCmd
	if err := c.write(ctx, func(p redis.Pipeliner) { total = p.HIncrBy(ctx, key, offerID, int64(quantity)) }); err != nil {
		return err
	}
	if total.Val() > catalog.MaxQuantity {
		if err := c.Redis.HIncrBy(ctx, key, offerID, int64(-quantity)).Err(); err != nil {
			return err
		}
		return ErrTooMany
	}
	return nil
}

func (c *Cart) Set(ctx context.Context, offerID string, quantity int) error {
	exists, err := c.Redis.HExists(ctx, key, offerID).Result()
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotInCart
	}
	return c.write(ctx, func(p redis.Pipeliner) { p.HSet(ctx, key, offerID, quantity) })
}

// Remove borra los campos indicados. Al quedar sin campos, Redis borra la clave.
func (c *Cart) Remove(ctx context.Context, offerIDs ...string) error {
	return c.write(ctx, func(p redis.Pipeliner) { p.HDel(ctx, key, offerIDs...) })
}
