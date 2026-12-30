import { useState } from 'react'
import { call, card, get, money, request, secondary, type Cart, type Offer, type Product } from '../api'

const clear = async () => {
  for (const i of (await get<Cart>('/cart')).items) await request('DELETE', `/cart/items/${i.offer_id}`)
}

// Las pruebas usan el mismo carrito que vos (hay un solo usuario): lo apartan y
// al terminar lo dejan como estaba.
async function withOwnCart(run: () => Promise<string>) {
  const before = (await get<Cart>('/cart')).items
  await clear()
  try {
    return await run()
  } finally {
    await clear()
    for (const i of before) await request('POST', '/cart/items', { offer_id: i.offer_id, quantity: i.quantity })
  }
}

async function productWithStock(offers: number) {
  const found = (await get<Product[]>('/products')).find((p) => p.offers.filter((o) => o.stock > 0).length >= offers)
  if (!found) throw new Error('no quedan productos con stock suficiente; subile el stock a alguna oferta')
  return found
}

const patch = (o: Offer, change: { price_cents?: number; stock?: number }) => request('PATCH', `/offers/${o.id}`, change)

const lastUnit = () => withOwnCart(async () => {
  const product = await productWithStock(1)
  const offer = product.buy_box!
  await patch(offer, { stock: 1 })
  try {
    await request('POST', '/cart/items', { offer_id: offer.id, quantity: 1 })
    // Los dos salen a la vez, sin esperar uno por el otro.
    const results = await Promise.all([call<{ error?: string }>('POST', '/checkout'), call<{ error?: string }>('POST', '/checkout')])
    const after = (await get<Product>(`/products/${product.id}`)).offers.find((o) => o.id === offer.id)!
    return [
      `${product.title}, de ${offer.seller_name}, con stock 1`,
      ...results.map((r, i) => `Checkout ${i + 1}: HTTP ${r.status}${r.status === 201 ? ', pedido creado' : `, ${r.data?.error}`}`),
      `Stock final: ${after.stock}`,
    ].join('\n')
  } finally {
    await patch(offer, { stock: offer.stock })
  }
})

async function priceWar() {
  const before = await productWithStock(2)
  const winner = before.buy_box!
  const rival = before.offers.find((o) => o.stock > 0 && o.id !== winner.id)!
  await patch(rival, { price_cents: Math.max(1, winner.price_cents - 100) })
  try {
    const after = (await get<Product>(`/products/${before.id}`)).buy_box!
    return [
      before.title,
      `Antes: ${winner.seller_name} a ${money(winner.price_cents)}, ${winner.reason}`,
      `${rival.seller_name} baja de ${money(rival.price_cents)} a ${money(winner.price_cents - 100)}`,
      `Después: ${after.seller_name} a ${money(after.price_cents)}, ${after.reason}`,
      'El precio original quedó restaurado.',
    ].join('\n')
  } finally {
    await patch(rival, { price_cents: rival.price_cents })
  }
}

const expire = () => withOwnCart(async () => {
  const offer = (await productWithStock(1)).buy_box!
  const cart = await request<Cart>('POST', '/cart/items', { offer_id: offer.id, quantity: 1 })
  const ttl = cart.expires_in_seconds
  if (ttl > 60) {
    return `El carrito vence en ${ttl} segundos, demasiado para esperar acá. Levantá el backend con un TTL corto y volvé a probar:\n\nCART_TTL_SECONDS=15 docker compose up -d backend`
  }
  const started = Date.now()
  while ((await get<Cart>('/cart')).items.length > 0) {
    if (Date.now() - started > (ttl + 10) * 1000) throw new Error('el carrito no venció a tiempo')
    await new Promise((done) => setTimeout(done, 500))
  }
  const { status, data } = await call<{ error?: string }>('POST', '/checkout')
  return `El carrito venció a los ${Math.round((Date.now() - started) / 1000)} segundos.\nCheckout: HTTP ${status}, ${data?.error}`
})

const experiments = [
  { title: 'Comprar la última unidad dos veces', run: lastUnit,
    why: 'Dos checkouts al mismo tiempo por la misma unidad. El primero bloquea la fila con SELECT FOR UPDATE; el segundo espera, ve stock 0 y recibe 409. Si llega cuando el carrito ya se vació, recibe 400. En ningún caso se vende dos veces. Crea un pedido real en Mis pedidos.' },
  { title: 'Cambiar un precio y ver la Buy Box', run: priceWar,
    why: 'Otro vendedor baja su precio $1 por debajo del ganador. La Buy Box no está guardada en ningún lado: se calcula en cada lectura, así que cambia al instante.' },
  { title: 'Dejar vencer el carrito', run: expire,
    why: 'Redis borra la clave cuando se cumple el TTL. No hay ningún proceso nuestro limpiando carritos, y no se pierde stock porque el carrito nunca lo reservó.' },
]

export default function Break({ onDone }: { onDone: () => void }) {
  const [results, setResults] = useState<Record<string, string>>({})
  const [running, setRunning] = useState('')

  async function start(title: string, run: () => Promise<string>) {
    setRunning(title)
    const text = await run().catch((e: Error) => `Falló: ${e.message}`)
    setResults((r) => ({ ...r, [title]: text }))
    setRunning('')
    onDone()
  }

  return (
    <section className="space-y-4">
      <h2 className="text-lg font-semibold">Cómo romperlo</h2>
      <ul className="space-y-4">
        {experiments.map((e) => (
          <li key={e.title} className={`${card} space-y-3`}>
            <h3 className="font-semibold">{e.title}</h3>
            <p className="max-w-prose text-sm text-slate-600">{e.why}</p>
            <button className={secondary} disabled={running !== ''} onClick={() => start(e.title, e.run)}>
              {running === e.title ? 'Probando…' : 'Probar'}
            </button>
            <pre role="status" className="whitespace-pre-wrap break-words text-sm empty:hidden">{results[e.title]}</pre>
          </li>
        ))}
      </ul>
    </section>
  )
}
