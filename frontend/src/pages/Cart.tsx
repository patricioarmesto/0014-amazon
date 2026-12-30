import { useState } from 'react'
import { call, card, days, input, maxQuantity, money, primary, request, secondary, type Cart as CartData, type Order } from '../api'

type Failure = { error?: string; shortages?: { offer_id: string; title: string; requested: number; available: number }[] }
type Props = { cart: CartData | null; error: string; setCart: (c: CartData) => void; reload: () => Promise<void> }

function expiry(seconds: number) {
  if (seconds >= 86400) return `${Math.round(seconds / 86400)} días`
  if (seconds >= 3600) return `${Math.round(seconds / 3600)} horas`
  if (seconds >= 60) return `${Math.round(seconds / 60)} minutos`
  return `${seconds} segundos`
}

export default function Cart({ cart, error, setCart, reload }: Props) {
  const [busy, setBusy] = useState(false)
  const [problems, setProblems] = useState<string[]>([])
  const [order, setOrder] = useState<Order | null>(null)

  async function change(method: 'PATCH' | 'DELETE', offerID: string, quantity?: number) {
    setBusy(true)
    setProblems([])
    try {
      setCart(await request<CartData>(method, `/cart/items/${offerID}`, quantity === undefined ? undefined : { quantity }))
    } catch (e) {
      setProblems([(e as Error).message])
      await reload() // pudo haber vencido: mostramos lo que hay de verdad
    } finally {
      setBusy(false)
    }
  }

  async function checkout() {
    setBusy(true) // evita que un doble click mande dos checkouts
    setProblems([])
    try {
      const { status, data } = await call<Order & Failure>('POST', '/checkout')
      if (status === 201) setOrder(data)
      else setProblems(data?.shortages?.map((s) => `${s.title}: pediste ${s.requested} y quedan ${s.available}.`) ?? [data?.error ?? `error ${status}`])
    } catch {
      setProblems(['Se cortó la conexión. Revisá Mis pedidos antes de reintentar.'])
    } finally {
      await reload()
      setBusy(false)
    }
  }

  if (order) return (
    <section className={`${card} space-y-2`} role="status">
      <h2 className="font-semibold">Pedido confirmado</h2>
      <p className="text-sm">Total cobrado: {money(order.total_cents)}. Es una simulación, no hay pago real.</p>
      <p className="text-sm"><a className="underline" href="#/pedidos">Seguir el envío en Mis pedidos</a></p>
    </section>
  )
  return (
    <section className="space-y-4">
      <h2 className="text-lg font-semibold">Carrito</h2>
      {(error || problems.length > 0) && (
        <div role="alert" className="rounded-md border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800">
          {error && <p>No se pudo cargar el carrito: {error}</p>}
          {problems.map((p) => <p key={p}>{p}</p>)}
        </div>
      )}
      {!cart ? !error && <p className="text-sm text-slate-600">Cargando…</p>
        : cart.items.length === 0 ? <p className="text-sm text-slate-600">El carrito está vacío. <a className="underline" href="#/">Ir al catálogo</a></p>
        : (
          <>
            <ul className="space-y-2">
              {cart.items.map((i) => (
                <li key={i.offer_id} className={`${card} flex flex-wrap items-center justify-between gap-4`}>
                  <div className="min-w-48 flex-1 text-sm">
                    <a className="font-medium hover:underline" href={`#/p/${i.product_id}`}>{i.title}</a>
                    <p className="text-slate-600">Vende {i.seller_name}, {days(i.shipping_days)}</p>
                    <p className="tabular-nums text-slate-600">{money(i.price_cents)} por unidad</p>
                    {i.quantity > i.stock && <p className="text-rose-700">{i.stock === 0 ? 'Se quedó sin stock.' : `Solo quedan ${i.stock}.`}</p>}
                  </div>
                  {/* Las opciones no se cortan en el stock: dejamos pedir de más para ver el 409. */}
                  <select className={input} aria-label={`Cantidad de ${i.title}`} disabled={busy} value={i.quantity}
                    onChange={(e) => change('PATCH', i.offer_id, Number(e.target.value))}>
                    {Array.from({ length: maxQuantity }, (_, n) => <option key={n}>{n + 1}</option>)}
                  </select>
                  <p className="w-28 text-right tabular-nums">{money(i.subtotal_cents)}</p>
                  <button className={secondary} disabled={busy} aria-label={`Quitar ${i.title}`} onClick={() => change('DELETE', i.offer_id)}>Quitar</button>
                </li>
              ))}
            </ul>
            <div className="flex flex-wrap items-center justify-between gap-4">
              <p className="text-sm text-slate-600">Vence en {expiry(cart.expires_in_seconds)} si no lo tocás. No reserva stock.</p>
              <div className="flex items-center gap-4">
                <p>Subtotal: <b className="tabular-nums">{money(cart.subtotal_cents)}</b></p>
                <button className={primary} disabled={busy} onClick={checkout}>{busy ? 'Procesando…' : 'Comprar'}</button>
              </div>
            </div>
          </>
        )}
    </section>
  )
}
