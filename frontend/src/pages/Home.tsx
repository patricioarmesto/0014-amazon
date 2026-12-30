import { useEffect, useState } from 'react'
import { card, categories, days, get, input, money, primary, type Product } from '../api'

export default function Home() {
  const [text, setText] = useState('')
  const [query, setQuery] = useState('')
  const [category, setCategory] = useState('')
  const [products, setProducts] = useState<Product[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    // `stale` descarta respuestas viejas que llegan después de una más nueva.
    let stale = false
    get<Product[]>(`/products?${new URLSearchParams({ query, category })}`)
      .then((p) => { if (!stale) { setProducts(p); setError('') } })
      .catch((e: Error) => { if (!stale) { setProducts(null); setError(`No se pudo cargar el catálogo: ${e.message}`) } })
    return () => { stale = true }
  }, [query, category])

  return (
    <>
      <form className="flex flex-wrap gap-2" role="search" onSubmit={(e) => { e.preventDefault(); setQuery(text.trim()) }}>
        <input className={`${input} min-w-48 flex-1`} type="search" aria-label="Buscar productos" placeholder="Buscar, por ejemplo auriculares"
          value={text} onChange={(e) => { setText(e.target.value); if (!e.target.value) setQuery('') }} />
        <select className={input} aria-label="Categoría" value={category} onChange={(e) => setCategory(e.target.value)}>
          <option value="">Todas las categorías</option>
          {Object.entries(categories).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
        </select>
        <button className={primary}>Buscar</button>
      </form>
      {error && <p role="alert" className="text-sm text-rose-700">{error}</p>}
      {!products && !error && <p className="text-sm text-slate-600">Cargando…</p>}
      {products?.length === 0 && <p className="text-sm text-slate-600">No hay productos para esa búsqueda. Probá con otra palabra o categoría.</p>}
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {products?.map((p) => (
          <li key={p.id}>
            <a href={`#/p/${p.id}`} className={`${card} flex h-full flex-col gap-1 hover:border-slate-400`}>
              <span className="text-xs text-slate-600">{categories[p.category] ?? p.category}</span>
              <h2 className="font-semibold">{p.title}</h2>
              {p.buy_box ? (
                <>
                  <p className="text-xl tabular-nums">{money(p.buy_box.price_cents)}</p>
                  <p className="text-sm text-slate-600">Vende {p.buy_box.seller_name}, {days(p.buy_box.shipping_days)}</p>
                  <p className="text-sm text-slate-600">Stock: {p.buy_box.stock}</p>
                </>
              ) : <p className="text-sm text-slate-600">Sin ofertas con stock</p>}
            </a>
          </li>
        ))}
      </ul>
    </>
  )
}
