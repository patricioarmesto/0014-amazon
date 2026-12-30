import { useEffect, useState } from 'react'
import { card, get, money, type Order } from '../api'

const steps = ['confirmado', 'preparando', 'enviado', 'entregado']

export default function Orders() {
  const [orders, setOrders] = useState<Order[] | null>(null)
  const [error, setError] = useState('')

  // Consultar cada 3 segundos alcanza: el estado cambia cada 20.
  useEffect(() => {
    const load = () => get<Order[]>('/orders').then((o) => { setOrders(o); setError('') })
      .catch(() => setError('No se pudieron actualizar los pedidos; reintentando.'))
    load()
    const timer = setInterval(load, 3000)
    return () => clearInterval(timer)
  }, [])

  return (
    <section className="space-y-4">
      <div>
        <h2 className="text-lg font-semibold">Mis pedidos</h2>
        <p className="text-sm text-slate-600">Un worker simula la logística y avanza cada pedido un paso cada 20 segundos.</p>
      </div>
      {error && <p role="alert" className="text-sm text-rose-700">{error}</p>}
      {!orders && !error && <p className="text-sm text-slate-600">Cargando…</p>}
      {orders?.length === 0 && <p className="text-sm text-slate-600">Todavía no compraste nada. <a className="underline" href="#/">Ir al catálogo</a></p>}
      <ul className="space-y-4">
        {orders?.map((o) => {
          const current = steps.indexOf(o.status)
          return (
            <li key={o.id} className={`${card} space-y-4`}>
              <div className="flex flex-wrap justify-between gap-2 text-sm">
                <p>Pedido <span className="font-mono">{o.id.slice(0, 8)}</span> · {new Date(o.created_at).toLocaleString('es-AR')}</p>
                <p className="font-semibold tabular-nums">{money(o.total_cents)}</p>
              </div>
              <ol className="grid grid-cols-4 gap-1 text-xs sm:text-sm">
                {steps.map((s, i) => (
                  <li key={s} aria-current={i === current ? 'step' : undefined}
                    className={`border-t-4 pt-1 ${i <= current ? 'border-teal-700' : 'border-slate-200 text-slate-500'} ${i === current ? 'font-semibold' : ''}`}>
                    {s}
                  </li>
                ))}
              </ol>
              <ul className="space-y-1 text-sm">
                {o.items.map((i) => (
                  <li key={i.product_id + i.seller_id} className="flex justify-between gap-4">
                    <span>{i.quantity} × {i.title_snapshot} <span className="text-slate-600">({i.seller_name})</span></span>
                    <span className="tabular-nums">{money(i.price_cents_snapshot * i.quantity)}</span>
                  </li>
                ))}
              </ul>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
