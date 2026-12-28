(function () {
  "use strict";
  const $ = (id) => document.getElementById(id);
  let book, units, today;

  // ---------- small helpers ----------
  // Text goes in as text nodes only, never as HTML.
  function el(tag, props, ...kids) {
    const node = Object.assign(document.createElement(tag), props);
    node.append(...kids.filter((k) => k !== null));
    return node;
  }
  const MONTHS = "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec".split(" ");
  const day = (iso) => { const [y, m, d] = iso.split("-"); return `${+d} ${MONTHS[m - 1]} ${y}`; };
  const byId = (items, id) => items.find((x) => x.id === id);
  const labelled = (k, v) => el("div", {}, el("span", { className: "k", textContent: k }), el("span", { className: "v", textContent: v }));

  function flash(text, level) {
    $("flash").textContent = text;
    $("flash").dataset.level = level;
    clearTimeout(flash.timer);
    if (level === "ok") flash.timer = setTimeout(() => { $("flash").textContent = ""; }, 4000);
  }

  async function api(method, path, body) {
    let res;
    try {
      res = await fetch("api/" + path, { method, body: body && JSON.stringify(body) });
    } catch {
      throw new Error("The planner is not running, so nothing was saved. Start it again and retry.");
    }
    const data = await res.json();
    if (!res.ok) throw new Error(data.error);
    return data;
  }

  // Every button and form goes through here, so no failure passes in silence.
  const guard = (fn) => async (event) => {
    if (event) event.preventDefault();
    try { await fn(event); } catch (e) { flash(e.message, "bad"); }
  };

  function whole(text, label) {
    if (!/^\d{1,9}$/.test(text)) throw new Error(`${label}: type a whole number${text ? `, not "${text}"` : ""}.`);
    return Number(text);
  }

  function options(select, items, placeholder) {
    const was = select.value;
    select.replaceChildren(el("option", { value: "", textContent: placeholder }),
      ...items.map(([value, text]) => el("option", { value: String(value), textContent: text })));
    select.value = items.some(([v]) => String(v) === was) ? was : "";
  }
  const materialOptions = () => book.materials.map((m) => [m.id, m.name]);
  const designOptions = () => book.designs.map((d) => [d.id, d.name]);

  // ---------- tabs ----------
  function show(name) {
    for (const b of document.querySelectorAll("[data-tab]")) {
      b.setAttribute("aria-pressed", String(b.dataset.tab === name));
      $("panel-" + b.dataset.tab).hidden = b.dataset.tab !== name;
    }
  }
  for (const b of document.querySelectorAll("[data-tab]")) {
    b.addEventListener("click", guard(async () => { show(b.dataset.tab); await refresh(); }));
  }

  // ---------- purchase list ----------
  function planRow(r) {
    const buying = r.buy !== "0";
    const left = r.daysLeft === 1 ? "1 day left" : `${r.daysLeft} days left`;
    const orderBy = !r.orderBy ? "Not known" : r.daysLeft < 0 ? `${day(r.orderBy)} (passed)` : r.daysLeft === 0 ? "Today" : `${day(r.orderBy)} (${left})`;
    const stock = r.stock === "" ? "stock not counted" : `${r.stock} ${r.unit} on the shelf (counted ${day(r.countedOn)})`;
    const coming = r.onOrder ? `, ${r.onOrder} ${r.unit} already ordered (expected ${day(r.expectedOn)})` : "";
    const uses = el("tbody", {}, ...r.uses.map((u) => el("tr", {},
      el("td", { textContent: u.order }), el("td", { textContent: u.design }),
      el("td", { className: "num", textContent: u.pieces }), el("td", { className: "num", textContent: `${u.qty} ${r.unit}` }))));
    const wrap = el("div", { className: "tablewrap", tabIndex: 0 }, el("table", { className: "breakdown" },
      el("thead", {}, el("tr", {}, el("th", { textContent: "Order" }), el("th", { textContent: "Design" }),
        el("th", { className: "num", textContent: "Pieces" }), el("th", { className: "num", textContent: "Needs" }))), uses));
    const buy = labelled("Buy", `${r.buy} ${r.unit}`);
    buy.className = "buy";
    return el("li", {},
      el("div", { className: "main" }, el("div", { className: "name", textContent: r.material }),
        buying ? buy : labelled("Needed", `${r.needed} ${r.unit}`),
        buying ? labelled("Order by", orderBy) : null),
      r.flags.length ? el("ul", { className: "rowflags" }, ...r.flags.map((f) => el("li", { className: f.code, textContent: f.text }))) : null,
      el("p", { className: "work", textContent: `${r.needed} ${r.unit} needed, ${stock}${coming}.${buying ? ` First needed on ${day(r.neededBy)}.` : ""}` }),
      el("details", {}, el("summary", { textContent: "Which orders need it" }), wrap),
      el("div", { className: "acts" }, el("button", { type: "button", className: "small", textContent: "Update stock or delivery",
        onclick: () => { show("materials"); editMaterial(byId(book.materials, r.materialId)); } })));
  }

  function drawPlan(p) {
    $("headline").textContent = p.headline;
    $("headline").dataset.level = p.level;
    const empty = p.level === "empty";
    $("plan-scope").textContent = `As of ${day(p.today)}.` + (empty ? "" : ` Covers: ${p.orders.join("; ")}.`);
    $("plan-start").hidden = !empty;
    $("plan-actions").hidden = $("plan-notes").hidden = empty;
    $("buy").replaceChildren(...p.buy.map(planRow));
    $("covered-box").hidden = !p.covered.length;
    $("covered").replaceChildren(...p.covered.map(planRow));
  }
  $("print").addEventListener("click", () => window.print());

  // ---------- lists ----------
  function listRow(kind, item, text, edit) {
    return el("li", {}, el("div", { className: "main two" },
      el("div", {}, el("div", { className: "name", textContent: item.name }), el("p", { className: "work", textContent: text })),
      el("div", { className: "acts" },
        el("button", { type: "button", className: "small", textContent: "Edit", ariaLabel: "Edit " + item.name, onclick: () => edit(item) }),
        el("button", { type: "button", className: "small", textContent: "Delete", ariaLabel: "Delete " + item.name, onclick: guard(async () => {
          if (!confirm(`Delete ${item.name}?`)) return;
          await api("DELETE", `${kind}/${item.id}`);
          const form = $(kind.slice(0, -1) + "-form");
          if (form.dataset.id === String(item.id)) form.reset();
          await refresh();
          flash(`Deleted ${item.name}.`, "ok");
        }) }))));
  }

  function drawLists() {
    const none = (text) => [el("li", { className: "work", textContent: text })];
    $("materials").replaceChildren(...(book.materials.length ? book.materials.map((m) => listRow("materials", m,
      (m.stock === "" ? "Stock not counted" : `${m.stock} ${m.unit} on the shelf, counted ${day(m.countedOn)}`)
      + (m.onOrder ? `. ${m.onOrder} ${m.unit} ordered, expected ${day(m.expectedOn)}` : "")
      + (m.leadDays === null ? ". No lead time set." : `. Lead time: ${m.leadDays} ${m.leadDays === 1 ? "day" : "days"}.`), editMaterial)) : none("No materials yet.")));
    $("designs").replaceChildren(...(book.designs.length ? book.designs.map((d) => listRow("designs", d,
      `For ${d.makes} ${d.makes === 1 ? "piece" : "pieces"}: ` + d.lines.map((l) =>
        `${byId(book.materials, l.materialId).name} ${l.qty} ${l.unit}${Number(l.waste) ? ` + ${l.waste}% waste` : ""}`).join(", ") + ".", editDesign)) : none("No designs yet.")));
    $("orders").replaceChildren(...(book.orders.length ? book.orders.map((o) => listRow("orders", o,
      `Work starts ${day(o.startOn)}: ` + o.lines.map((l) => `${l.pieces} × ${byId(book.designs, l.designId).name}`).join(", ") + ".", editOrder)) : none("No orders yet.")));
  }

  // ---------- forms ----------
  let serial = 0;
  function field(label, input) {
    input.id = "f" + ++serial;
    return el("div", { className: "field" }, el("label", { htmlFor: input.id, textContent: label }), input);
  }
  const removeButton = (what) => el("button", { type: "button", className: "small", textContent: "Remove", ariaLabel: `Remove this ${what}`,
    onclick: (e) => e.target.closest(".line").remove() });

  function materialUnits(row) {
    const m = byId(book.materials, Number(row.querySelector("[data-f=material]").value));
    const unit = row.querySelector("[data-f=unit]");
    const kind = m && units.find((u) => u.code === m.unit).kind;
    options(unit, units.filter((u) => u.kind === kind).map((u) => [u.code, u.code]), "Choose");
  }

  function addDesignLine(line) {
    const material = el("select"), qty = el("input", { type: "text", inputMode: "decimal" }), unit = el("select"),
      waste = el("input", { type: "text", inputMode: "decimal" });
    material.dataset.f = "material"; qty.dataset.f = "qty"; unit.dataset.f = "unit"; waste.dataset.f = "waste";
    options(material, materialOptions(), "Choose a material");
    const row = el("div", { className: "line" }, field("Material", material), field("Quantity", qty), field("Unit", unit),
      field("Extra for waste, %", waste), removeButton("material"));
    // A quantity typed for one material must not carry over to another.
    material.addEventListener("change", () => { qty.value = waste.value = ""; materialUnits(row); });
    if (line) { material.value = line.materialId; qty.value = line.qty; waste.value = line.waste; }
    materialUnits(row);
    if (line) unit.value = line.unit;
    $("d-lines").append(row);
  }

  function addOrderLine(line) {
    const design = el("select"), pieces = el("input", { type: "text", inputMode: "numeric" });
    design.dataset.f = "design"; pieces.dataset.f = "pieces";
    options(design, designOptions(), "Choose a design");
    if (line) { design.value = line.designId; pieces.value = line.pieces; }
    $("o-lines").append(el("div", { className: "line" }, field("Design", design), field("Pieces still to make", pieces), removeButton("design")));
  }

  const linesOf = (box, read) => [...$(box).children].map((row) => read((f) => row.querySelector(`[data-f=${f}]`).value.trim()));

  function setUnitLabels() {
    const code = $("m-unit").value;
    for (const s of document.querySelectorAll("[data-unit]")) s.textContent = code ? `(${code})` : "";
  }

  // One form handles adding and editing: data-id says which entry it holds.
  function wire(kind, noun, clear, read) {
    const form = $(noun + "-form"), title = form.querySelector("[data-title]"), addTitle = title.textContent;
    form.addEventListener("reset", () => setTimeout(() => { delete form.dataset.id; title.textContent = addTitle; clear(); }));
    form.addEventListener("submit", guard(async () => {
      const saved = await api("PUT", kind, { id: Number(form.dataset.id || 0), ...read() });
      form.reset();
      await refresh();
      flash(`Saved ${saved.name}.`, "ok");
    }));
    return (item, fill) => {
      form.dataset.id = item.id;
      title.textContent = "Edit " + item.name;
      fill();
      form.scrollIntoView({ block: "center" });
      form.querySelector("input").focus();
    };
  }

  const holdMaterial = wire("materials", "material", () => { $("m-unit").disabled = false; setUnitLabels(); }, () => {
    const was = byId(book.materials, Number($("material-form").dataset.id)), stock = $("m-stock").value.trim(), onOrder = $("m-onorder").value.trim();
    // A recount that already holds the delivery, with the delivery left listed, counts it twice and buys too little.
    if (was && stock !== was.stock && onOrder && onOrder === was.onOrder && !confirm(`You changed the shelf count, and ${onOrder} ${was.unit} is still listed as already ordered (expected ${was.expectedOn ? day(was.expectedOn) : "no date"}). If that delivery is on the shelf now, it would be counted twice: empty "Already ordered" first. Save as it is?`)) {
      throw new Error("Nothing was saved.");
    }
    return {
      name: $("m-name").value, unit: $("m-unit").value, stock, countedOn: $("m-counted").value,
      onOrder, expectedOn: $("m-expected").value,
      leadDays: $("m-lead").value.trim() === "" ? null : whole($("m-lead").value.trim(), "Lead time"),
    };
  });
  function editMaterial(m) {
    holdMaterial(m, () => {
      $("m-name").value = m.name; $("m-unit").value = m.unit; $("m-unit").disabled = true;
      $("m-stock").value = m.stock; $("m-counted").value = m.countedOn;
      $("m-onorder").value = m.onOrder; $("m-expected").value = m.expectedOn;
      $("m-lead").value = m.leadDays === null ? "" : m.leadDays;
      setUnitLabels();
    });
  }
  $("m-unit").addEventListener("change", setUnitLabels);
  // A new stock figure is a new count, so its date moves with it.
  $("m-stock").addEventListener("input", () => { $("m-counted").value = $("m-stock").value.trim() ? today : ""; });

  const holdDesign = wire("designs", "design", () => { $("d-lines").replaceChildren(); addDesignLine(); }, () => ({
    name: $("d-name").value, makes: whole($("d-makes").value.trim(), "Pieces the quantities make"),
    lines: linesOf("d-lines", (v) => ({ materialId: Number(v("material")), qty: v("qty"), unit: v("unit"), waste: v("waste") })),
  }));
  function editDesign(d) {
    holdDesign(d, () => {
      $("d-name").value = d.name; $("d-makes").value = d.makes;
      $("d-lines").replaceChildren(); d.lines.forEach(addDesignLine);
    });
  }
  $("design-form").querySelector("[data-add]").addEventListener("click", () => addDesignLine());

  const holdOrder = wire("orders", "order", () => { $("o-lines").replaceChildren(); addOrderLine(); }, () => ({
    name: $("o-name").value, startOn: $("o-start").value,
    lines: linesOf("o-lines", (v) => ({ designId: Number(v("design")), pieces: whole(v("pieces"), "Pieces still to make") })),
  }));
  function editOrder(o) {
    holdOrder(o, () => {
      $("o-name").value = o.name; $("o-start").value = o.startOn;
      $("o-lines").replaceChildren(); o.lines.forEach(addOrderLine);
    });
  }
  $("order-form").querySelector("[data-add]").addEventListener("click", () => addOrderLine());

  // ---------- load ----------
  async function refresh() {
    const [state, plan] = await Promise.all([api("GET", "book"), api("GET", "plan")]);
    ({ book, units, today } = state);
    $("data-file").textContent = state.dataFile;
    drawPlan(plan);
    drawLists();
    // A half-filled form keeps what was chosen while its choices are brought up to date.
    for (const s of document.querySelectorAll("[data-f=material]")) options(s, materialOptions(), "Choose a material");
    for (const s of document.querySelectorAll("[data-f=design]")) options(s, designOptions(), "Choose a design");
  }

  guard(async () => {
    await refresh();
    options($("m-unit"), units.map((u) => [u.code, `${u.code} (${u.kind})`]), "Choose a unit");
    addDesignLine();
    addOrderLine();
  })();
  // A page left open overnight must not go on showing yesterday's days left.
  document.addEventListener("visibilitychange", () => { if (!document.hidden) guard(refresh)(); });
})();
