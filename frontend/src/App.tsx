import { useCallback, useEffect, useState } from 'react'
import { get, type Cart as CartData } from './api'
import Break from './pages/Break'
import Cart from './pages/Cart'
import Dashboard from './pages/Dashboard'
import Detail from './pages/Detail'
import Home from './pages/Home'
import Orders from './pages/Orders'

const links = [
  ['#/', 'Catálogo'],
  ['#/pedidos', 'Mis pedidos'],
  ['#/dashboard', 'Dashboard'],
  ['#/romper', 'Cómo romperlo'],
  ['#/carrito', 'Carrito'],
]

// Con seis pantallas alcanza el hash de la URL; no hace falta un router.
function useHash() {
  const [hash, setHash] = useState(location.hash || '#/')
  useEffect(() => {
    const update = () => setHash(location.hash || '#/')
    addEventListener('hashchange', update)
    return () => removeEventListener('hashchange', update)
  }, [])
  return hash
}

export default function App() {
  const hash = useHash()
  const [cart, setCart] = useState<CartData | null>(null)
  const [cartError, setCartError] = useState('')
  const reloadCart = useCallback(
    () => get<CartData>('/cart').then((c) => { setCart(c); setCartError('') }).catch((e: Error) => setCartError(e.message)),
    [],
  )
  // Al cambiar de pantalla se vuelve a pedir: el precio, el stock o el
  // vencimiento pueden haber cambiado desde la última vez.
  useEffect(() => { reloadCart() }, [hash, reloadCart])

  const units = cart?.items.reduce((n, i) => n + i.quantity, 0) ?? 0
  const id = hash.startsWith('#/p/') ? hash.slice(4) : null
  return (
    <main className="mx-auto max-w-5xl space-y-6 p-4">
      <header className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-2 border-b border-slate-200 pb-4">
        <h1 className="text-xl font-bold">¿Cómo funciona Amazon?</h1>
        <nav className="flex flex-wrap gap-x-4 gap-y-2 text-sm">
          {links.map(([href, text]) => (
            <a key={href} href={href} aria-current={hash === href ? 'page' : undefined}
              className={hash === href ? 'font-semibold underline underline-offset-4' : 'text-slate-600 hover:underline'}>
              {text}{href === '#/carrito' && units > 0 && ` (${units})`}
            </a>
          ))}
        </nav>
      </header>
      {id ? <Detail key={id} id={id} setCart={setCart} />
        : hash === '#/carrito' ? <Cart cart={cart} error={cartError} setCart={setCart} reload={reloadCart} />
        : hash === '#/pedidos' ? <Orders />
        : hash === '#/dashboard' ? <Dashboard />
        : hash === '#/romper' ? <Break onDone={reloadCart} />
        : <Home />}
    </main>
  )
}
