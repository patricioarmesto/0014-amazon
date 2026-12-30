import { useEffect, useState } from 'react'
import { Bar, BarChart, CartesianGrid, LabelList, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { card, categories, get, money } from '../api'

type Point = { name: string; amount_cents: number }

const short = (cents: number) =>
  (cents / 100).toLocaleString('es-AR', { style: 'currency', currency: 'ARS', notation: 'compact', maximumFractionDigits: 1 })

const reports = [
  { title: 'Ventas por día (UTC)', path: '/api/stats?by-day', field: 'day', label: (v: string) => v.split('-').reverse().slice(0, 2).join('/') },
  { title: 'Ventas por categoría', path: '/api/stats?by-category', field: 'category', label: (v: string) => categories[v] ?? v },
  { title: 'Ventas por vendedor', path: '/api/stats?by-seller', field: 'seller_name', label: (v: string) => v },
]

const bar = { dataKey: 'amount_cents', name: 'Ventas', fill: '#0f766e', maxBarSize: 24, isAnimationActive: false }
const label = { dataKey: 'amount_cents', formatter: short, fontSize: 12, fill: '#334155' }

function Chart({ title, points, vertical }: { title: string; points: Point[]; vertical: boolean }) {
  return (
    <section className={card}>
      <h3 className="mb-3 font-semibold">{title}</h3>
      {points.length === 0 ? <p className="text-sm text-slate-600">Todavía no hay ventas.</p> : (
        <>
          <ResponsiveContainer width="100%" height={220}>
            {vertical ? (
              <BarChart data={points} margin={{ top: 20 }}>
                <CartesianGrid vertical={false} stroke="#e2e8f0" />
                <XAxis dataKey="name" fontSize={12} tickLine={false} />
                <YAxis tickFormatter={short} fontSize={12} width={64} tickLine={false} axisLine={false} />
                <Tooltip formatter={(v: number) => money(v)} cursor={{ fill: '#f1f5f9' }} />
                <Bar {...bar} radius={[4, 4, 0, 0]} />
              </BarChart>
            ) : (
              // Nombres largos: con barras horizontales se leen sin girarlos.
              <BarChart data={points} layout="vertical" margin={{ right: 64 }}>
                <XAxis type="number" hide />
                <YAxis type="category" dataKey="name" fontSize={12} width={110} tickLine={false} />
                <Tooltip formatter={(v: number) => money(v)} cursor={{ fill: '#f1f5f9' }} />
                <Bar {...bar} radius={[0, 4, 4, 0]}><LabelList {...label} position="right" /></Bar>
              </BarChart>
            )}
          </ResponsiveContainer>
          <details className="mt-2 text-sm">
            <summary className="cursor-pointer text-slate-600">Ver como tabla</summary>
            <table className="mt-2 w-full">
              <tbody>
                {points.map((p) => (
                  <tr key={p.name} className="border-t border-slate-100">
                    <th scope="row" className="py-1 text-left font-normal">{p.name}</th>
                    <td className="py-1 text-right tabular-nums">{money(p.amount_cents)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </details>
        </>
      )}
    </section>
  )
}

export default function Dashboard() {
  const [data, setData] = useState<Point[][] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    const load = () => Promise.all(reports.map((r) => get<Record<string, string | number>[]>(r.path)
      .then((rows) => rows.map((row) => ({ name: r.label(String(row[r.field])), amount_cents: Number(row.amount_cents) })))))
      .then((d) => { setData(d); setError('') })
      .catch(() => setError('Los reportes no están disponibles; reintentando.'))
    load()
    const timer = setInterval(load, 3000)
    return () => clearInterval(timer)
  }, [])

  return (
    <div className="space-y-4">
      <div>
        <h2 className="text-lg font-semibold">Dashboard</h2>
        <p className="text-sm text-slate-600">Sale de ClickHouse, que se entera de cada venta por Kafka. Puede tardar un instante.</p>
      </div>
      {error && <p role="alert" className="text-sm text-rose-700">{error}</p>}
      {!data && !error && <p className="text-sm text-slate-600">Cargando…</p>}
      {data && (
        <div className="grid gap-4 md:grid-cols-2">
          {reports.map((r, i) => (
            <div key={r.title} className={i === 0 ? 'md:col-span-2' : ''}><Chart title={r.title} points={data[i]} vertical={i === 0} /></div>
          ))}
        </div>
      )}
    </div>
  )
}
