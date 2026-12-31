// Buy Box: filtra por stock y desempata variable por variable, como catalog.Rank.
StudyBook.recorder('buybox', function (inp, R) {
  var n = inp.prices.length;
  if (n < 1 || n > 6) throw 'Usá entre 1 y 6 vendedores.';
  if ([inp.days, inp.ratings, inp.stocks].some(function (l) { return l.length !== n; }))
    throw 'Las cuatro listas tienen que tener la misma cantidad de números (' + n + ').';
  var alive = inp.prices.map(function (_, i) { return i; });
  var out = {};
  function rows(hl) {
    return {rows: [
      {label: 'Precio (centavos)', arr: inp.prices, hl: hl, base: 1},
      {label: 'Envío (días)', arr: inp.days, hl: hl, base: 1},
      {label: 'Rating', arr: inp.ratings, hl: hl, base: 1},
      {label: 'Stock', arr: inp.stocks, hl: hl, base: 1}]};
  }
  function hlOf(win) {
    var h = {};
    for (var i = 0; i < n; i++) h[i] = out[i] ? 'dim' : (win && win.indexOf(i) >= 0 ? 'cmp' : '');
    return h;
  }
  R.head = ['Paso', 'Vendedores que siguen'];
  R.snap(rows({}), {line: 0, msg: 'Hay **' + n + '** ofertas. Cada columna es un vendedor (1 a ' + n + ').'});
  alive.forEach(function (i) { if (inp.stocks[i] <= 0) out[i] = 1; });
  alive = alive.filter(function (i) { return !out[i]; });
  if (!alive.length) {
    R.snap(rows(hlOf()), {line: 1, msg: 'Nadie tiene stock: **no hay Buy Box** (el valor guardado es NULL).'});
    R.log('Sin stock', '(ninguno)');
    return;
  }
  R.snap(rows(hlOf(alive)), {line: 1, msg: 'Se descartan las ofertas **sin stock**. Quedan: ' + alive.map(function (i) { return i + 1; }).join(', ') + '.'});
  R.log('Con stock', alive.map(function (i) { return i + 1; }).join(', '));
  var rules = [
    {name: 'Menor precio', f: function (i) { return inp.prices[i]; }, line: 2, best: Math.min},
    {name: 'Menor envío', f: function (i) { return inp.days[i]; }, line: 3, best: Math.min},
    {name: 'Mayor rating', f: function (i) { return inp.ratings[i]; }, line: 4, best: Math.max}];
  for (var r = 0; r < rules.length && alive.length > 1; r++) {
    var rule = rules[r], b = rule.best.apply(null, alive.map(rule.f));
    var keep = alive.filter(function (i) { return rule.f(i) === b; });
    alive.forEach(function (i) { if (keep.indexOf(i) < 0) out[i] = 1; });
    alive = keep;
    R.snap(rows(hlOf(alive)), {line: rule.line, msg: '**' + rule.name + ':** ' + (alive.length > 1 ? 'hay empate, siguen ' + alive.map(function (i) { return i + 1; }).join(' y ') + '.' : 'gana el vendedor **' + (alive[0] + 1) + '**.')});
    R.log(rule.name, alive.map(function (i) { return i + 1; }).join(', '));
  }
  if (alive.length > 1) {
    alive.forEach(function (i, k) { if (k) out[i] = 1; });
    R.snap(rows(hlOf([alive[0]])), {line: 5, msg: 'Empate total: se desempata por **id de vendedor**, así el resultado no depende del orden de las filas. Gana el ' + (alive[0] + 1) + '.'});
    R.log('Id de vendedor', alive[0] + 1);
  }
  R.snap(rows(hlOf([alive[0]])), {line: 6, msg: 'La Buy Box es del vendedor **' + (alive[0] + 1) + '**.'});
});

// La última unidad: dos checkouts a la vez, con y sin SELECT ... FOR UPDATE.
StudyBook.recorder('last-unit', function (inp, R) {
  var lock = inp.mode === 'lock', lines = [], stock = 1;
  R.head = ['Paso', 'Stock en la base'];
  function add(txt, line, hl) {
    lines.push(txt);
    R.snap({lines: lines.slice(), hl: lines.length - 1}, {line: line, msg: txt, vars: {stock: stock}});
    R.log(txt.replace(/\*\*/g, ''), stock);
  }
  add('Stock inicial: **1** unidad. A y B hacen checkout al mismo tiempo.', -1);
  if (!lock) {
    add('A lee el stock: ve **1**. Alcanza.', 0);
    add('B lee el stock: ve **1**. Alcanza (todavía nadie descontó).', 0);
    stock = 0; add('A descuenta y crea su pedido. Stock: 0.', 2);
    stock = -1; add('B descuenta y crea su pedido. Stock: **-1**. Vendimos algo que no existe.', 2);
    add('La base frena este caso solo si hay un `CHECK (stock >= 0)`: B recibe un error en vez de un pedido válido.', -1);
  } else {
    add('A ejecuta `SELECT ... FOR UPDATE`: **bloquea** la fila y ve stock 1.', 0);
    add('B ejecuta el mismo SELECT: **espera** porque la fila está bloqueada.', 0);
    stock = 0; add('A descuenta, crea el pedido y hace COMMIT. Stock: 0.', 2);
    add('B se desbloquea y **lee 0**: no alcanza.', 1);
    add('B hace rollback y responde **409** con el faltante. Nadie compró de más.', 3);
  }
});

// Consistencia eventual de la Buy Box guardada.
StudyBook.recorder('buybox-lag', function (inp, R) {
  var lag = inp.lag === 'slow', lines = [], shown = 'Depósito Central (\\$89.000)';
  R.head = ['Paso', 'Buy Box guardada'];
  function add(txt, line) {
    lines.push(txt);
    R.snap({lines: lines.slice(), hl: lines.length - 1}, {line: line, msg: txt, vars: {guardada: shown}});
    R.log(txt.replace(/\*\*/g, ''), shown);
  }
  add('Estado inicial: la Buy Box guardada es **' + shown + '**.', -1);
  add('Una persona compra todo el stock de Depósito Central. El checkout hace COMMIT en Postgres.', 0);
  add('El backend publica `offer.changed` en `offers.events` **después** del commit.', 1);
  if (lag) add('El consumer está **atrasado**: el evento espera en Kafka. Mientras tanto la grilla sigue mostrando ' + shown + '.', 2);
  else add('El consumer recibe el evento enseguida.', 2);
  add('El consumer **relee las ofertas** del producto, aplica `Rank` y guarda el resultado.', 3);
  shown = 'Casa Lucía (\\$95.000)';
  add('La Buy Box guardada ahora es **' + shown + '**.', 4);
  add('Durante todo este tiempo, el carrito y el checkout leyeron precio y stock de `offers`, no de la Buy Box: **nunca se cobró un precio viejo**.', -1);
});
