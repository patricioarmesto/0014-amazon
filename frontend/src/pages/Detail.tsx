import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { card, categories, days, get, input, money, primary, request, secondary, type Cart, type Offer, type ProductDetail } from '../api'

export default function Detail({ id, setCart }: { id: string; setCart: (c: Cart) => void }) {
  const [product, setProduct] = useState<ProductDetail | null>(null)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback(() => get<ProductDetail>(`/products/${id}`).then(setProduct), [id])
  const failed = (e: Error) => setMessage({ ok: false, text: e.message })
  // La Buy Box se recalcula aparte, por Kafka: volvemos a consultar para verla
  // cambiar. Si una consulta falla queda lo último que se vio y se reintenta.
  useEffect(() => {
    load().catch(failed)
    const timer = setInterval(() => load().catch(() => {}), 1000)
    return () => clearInterval(timer)
  }, [load])

  async function run(action: () => Promise<string>) {
    setBusy(true)
    try {
      setMessage({ ok: true, text: await action() })
    } catch (e) {
      failed(e as Error)
    } finally {
      setBusy(false)
    }
  }

  // Al carrito va una oferta, no un producto: hay que saber a quién se le compra.
  const add = (o: Offer) => run(async () => {
    setCart(await request<Cart>('POST', '/cart/items', { offer_id: o.id, quantity: 1 }))
    return `Agregaste 1 unidad de ${o.seller_name} al carrito.`
  })

  const save = (o: Offer) => (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const f = new FormData(e.currentTarget)
    run(async () => {
      await request('PATCH', `/offers/${o.id}`, { price_cents: Math.round(Number(f.get('price')) * 100), stock: Number(f.get('stock')) })
      await load()
      return `Oferta de ${o.seller_name} actualizada. La Buy Box se recalcula por Kafka.`
    })
  }

  if (!product) return <p role="status" className="text-sm">{message ? `No se pudo cargar el producto: ${message.text}` : 'Cargando…'}</p>
  const box = product.buy_box
  return (
    <article className="space-y-6">
      <div className="grid gap-6 md:grid-cols-[1fr_18rem]">
        <div className="space-y-2">
          <p className="text-sm text-slate-600">{categories[product.category] ?? product.category} · SKU {product.sku}</p>
          <h2 className="text-2xl font-semibold">{product.title}</h2>
          <p>{product.description}</p>
        </div>
        <section className={`${card} space-y-2 self-start`} aria-label="Buy Box">
          {box ? (
            <>
              <p className="text-2xl tabular-nums">{money(box.price_cents)}</p>
              <p className="text-sm">Vende <b>{box.seller_name}</b>, {days(box.shipping_days)}</p>
              <p className="text-sm text-slate-600">{box.seller_name} {box.reason}.</p>
              <button className={`${primary} w-full`} disabled={busy} onClick={() => add(box)}>Agregar al carrito</button>
            </>
          ) : <p className="text-sm">Nadie tiene stock, así que no hay Buy Box. El producto sigue en el catálogo.</p>}
        </section>
      </div>
      <p role="status" className={`min-h-5 text-sm ${message?.ok ? 'text-emerald-700' : 'text-rose-700'}`}>{message?.text}</p>
      <section className="space-y-3">
        <div>
          <h3 className="font-semibold">Todas las ofertas</h3>
          <p className="text-sm text-slate-600">Cambiá un precio o un stock y mirá si cambia la ganadora.</p>
        </div>
        <ul className="space-y-2">
          {product.offers.map((o) => {
            const wins = o.id === box?.id
            return (
              <li key={o.id} className={`${card} flex flex-wrap items-end justify-between gap-4 ${wins ? 'border-teal-700 bg-teal-50' : ''}`}>
                <div className="min-w-40 text-sm">
                  <p className="font-medium">{o.seller_name}{wins && <span className="ml-2 rounded bg-teal-700 px-1.5 py-0.5 text-xs text-white">Buy Box</span>}</p>
                  <p className="text-slate-600">Rating {o.seller_rating} · {days(o.shipping_days)}</p>
                  <p className="tabular-nums">{money(o.price_cents)} · {o.stock > 0 ? `stock ${o.stock}` : 'sin stock'}</p>
                </div>
                {/* La key remonta el formulario cuando cambia la oferta, para que muestre los valores nuevos. */}
                <form key={`${o.price_cents}-${o.stock}`} className="flex flex-wrap items-end gap-2" onSubmit={save(o)}>
                  <label className="text-xs text-slate-600">Precio ($)
                    <input className={`${input} block w-32`} name="price" type="number" min="0.01" max="1000000" step="0.01" required defaultValue={o.price_cents / 100} />
                  </label>
                  <label className="text-xs text-slate-600">Stock
                    <input className={`${input} block w-24`} name="stock" type="number" min="0" max="1000000" step="1" required defaultValue={o.stock} />
                  </label>
                  <button className={secondary} disabled={busy}>Guardar</button>
                  <button type="button" className={secondary} disabled={busy || o.stock === 0} onClick={() => add(o)}>Agregar esta</button>
                </form>
              </li>
            )
          })}
        </ul>
        {product.offers.length === 0 && <p className="text-sm text-slate-600">Todavía no lo vende nadie.</p>}
      </section>
    </article>
  )
}
