import { useState } from 'react'
import { call, card, get, money, request, secondary, type Cart, type Offer, type Product, type ProductDetail } from '../api'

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

// Las ofertas vienen ordenadas y al día: offers[0] es la que tiene que ganar. La
// Buy Box guardada puede ir un paso atrás, así que esperamos a que coincidan.
async function settled(id: string) {
  const started = performance.now()
  for (;;) {
    const p = await get<ProductDetail>(`/products/${id}`)
    const [best] = p.offers
    const ms = Math.round(performance.now() - started)
    if (p.buy_box?.id === best.id && p.buy_box.price_cents === best.price_cents) return { product: p, box: p.buy_box, ms }
    if (ms > 10000) throw new Error('la Buy Box no se actualizó; mirá los logs del backend')
    await new Promise((done) => setTimeout(done, 10))
  }
}

async function productWithStock(offers: number) {
  for (const { id } of (await get<Product[]>('/products')).filter((p) => p.buy_box)) {
    const p = await get<ProductDetail>(`/products/${id}`)
    if (p.offers.filter((o) => o.stock > 0).length >= offers) return p
  }
  throw new Error('no quedan productos con stock suficiente; subile el stock a alguna oferta')
}

const patch = (o: Offer, change: { price_cents?: number; stock?: number }) => request('PATCH', `/offers/${o.id}`, change)

const lastUnit = () => withOwnCart(async () => {
  const product = await productWithStock(1)
  const offer = product.offers[0]
  await patch(offer, { stock: 1 })
  try {
    await request('POST', '/cart/items', { offer_id: offer.id, quantity: 1 })
    // Los dos salen a la vez, sin esperar uno por el otro.
    const results = await Promise.all([call<{ error?: string }>('POST', '/checkout'), call<{ error?: string }>('POST', '/checkout')])
    const after = (await get<ProductDetail>(`/products/${product.id}`)).offers.find((o) => o.id === offer.id)!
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
  const { product, box: winner } = await settled((await productWithStock(2)).id)
  const rival = product.offers[1]
  const price = Math.max(1, winner.price_cents - 100)
  await patch(rival, { price_cents: price })
  try {
    const { box: after, ms } = await settled(product.id)
    return [
      product.title,
      `Antes: ${winner.seller_name} a ${money(winner.price_cents)}, ${winner.reason}`,
      `${rival.seller_name} baja de ${money(rival.price_cents)} a ${money(price)}`,
      `Después: ${after.seller_name} a ${money(after.price_cents)}, ${after.reason}`,
      `La Buy Box tardó unos ${ms} ms en actualizarse desde que respondió el cambio de precio.`,
      'El precio original quedó restaurado.',
    ].join('\n')
  } finally {
    await patch(rival, { price_cents: rival.price_cents })
  }
}

const expire = () => withOwnCart(async () => {
  const offer = (await productWithStock(1)).offers[0]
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
    why: 'Otro vendedor baja su precio $1 por debajo del ganador. El cambio publica un evento en Kafka y un consumer recalcula y guarda la Buy Box del producto. Es consistencia eventual: por un instante el catálogo muestra a la ganadora anterior.' },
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
