export type Offer = {
  id: string
  seller_id: string
  seller_name: string
  seller_rating: number
  price_cents: number
  stock: number
  shipping_days: number
}
export type Product = {
  id: string
  sku: string
  title: string
  description: string
  category: string
  buy_box: (Offer & { reason: string }) | null
}
export type ProductDetail = Product & { offers: Offer[] }
export type CartItem = {
  offer_id: string
  product_id: string
  title: string
  seller_name: string
  price_cents: number
  stock: number
  shipping_days: number
  quantity: number
  subtotal_cents: number
}
export type Cart = { items: CartItem[]; subtotal_cents: number; expires_in_seconds: number }
export type Order = {
  id: string
  status: string
  total_cents: number
  created_at: string
  items: { product_id: string; seller_id: string; seller_name: string; title_snapshot: string; price_cents_snapshot: number; quantity: number }[]
}

export const categories: Record<string, string> = {
  audio: 'Audio', computacion: 'Computación', hogar: 'Hogar', libros: 'Libros',
}
export const maxQuantity = 20

export const money = (cents: number) =>
  (cents / 100).toLocaleString('es-AR', { style: 'currency', currency: 'ARS', maximumFractionDigits: cents % 100 ? 2 : 0 })
export const days = (n: number) => (n === 0 ? 'llega hoy' : n === 1 ? 'llega en 1 día' : `llega en ${n} días`)

export async function call<T>(method: string, path: string, body?: unknown): Promise<{ status: number; data: T }> {
  const res = await fetch(path, { method, body: body === undefined ? undefined : JSON.stringify(body) })
  return { status: res.status, data: await res.json().catch(() => null) }
}

// request es para los casos donde cualquier error se muestra igual. Cuando el
// código importa (el 409 del checkout) se usa call.
export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const { status, data } = await call<T>(method, path, body)
  if (status >= 300) throw new Error((data as { error?: string } | null)?.error ?? `error ${status}`)
  return data
}
export const get = <T,>(path: string) => request<T>('GET', path)

const focus = 'focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-teal-700'
export const input = `rounded-md border border-slate-300 bg-white px-3 py-2 text-sm ${focus}`
export const primary = `rounded-md bg-teal-700 px-4 py-2 text-sm font-medium text-white hover:bg-teal-800 disabled:opacity-50 ${focus}`
export const secondary = `rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm hover:bg-slate-100 disabled:opacity-50 ${focus}`
export const card = 'rounded-lg border border-slate-200 bg-white p-4'
