# Phase 3B — Coffee Shop QR Ordering UI Prototype

**Status:** Prototype / design only for the interactive prototype itself. Phase 3B
**is now implemented** (2026-12-24: migration `000005_menu_options`, merchant +
guest option/price endpoints, merchant options editor, guest configuration
sheet). This document remains the UI contract those screens were built from.
**Scope owner decisions:** see §6 (assumptions) and §7 (open decisions).
**Implementation status & mapping:** the merchant editor is
`components/menu/menu-item-options-editor.tsx` (screen B) and the reusable guest
sheet is `components/menu/product-config-sheet.tsx` (screen D), wired from the
dashboard menu and the QR menu respectively. §7 open decisions #1/#2 are resolved
by ADR-020 (single `OptionGroup` model; additive delta for both variants and
modifiers). The `/design/phase-3b` route remains a throwaway prototype.

This document describes the interactive, code-based UI prototype for Phase 3B
(menu variants & modifiers — "options") on a multi-tenant QR ordering SaaS for
coffee shops and cafés. It does not replace `PRD.md`, `ARCHITECTURE.md`,
`DATABASE.md`, `API.md`, `SECURITY.md`, `DECISIONS.md`, or `UI-UX.md`; when
contracts change, those documents remain the source of truth.

The prototype is built entirely from React components, Tailwind CSS, and local
mock data. There are **no network calls**, no server actions, and no changes to
existing screens. Per the brief, no AI image generation was used and no PNG,
PDF, or generated image files are part of this deliverable — product imagery is
intentionally omitted and the screens render a built-in placeholder tile.

---

## 1. Where the prototype lives

| Path                                                           | Purpose                                                                                    |
| -------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `apps/web/src/app/design/phase-3b/page.tsx`                    | The design board route (`/design/phase-3b`). Composes screens A–E and owns all live state. |
| `apps/web/src/components/design/phase-3b/mock-data.ts`         | Types, sample menu, cart sample, pricing helpers, recommendation helper.                   |
| `apps/web/src/components/design/phase-3b/primitives.tsx`       | Prototype-only UI primitives (`PhoneFrame`, `SegmentedControl`, `Switch`, `Stepper`).      |
| `apps/web/src/components/design/phase-3b/options-editor.tsx`   | Screen B — the variant & modifier editor (screen A dialog + board panel).                  |
| `apps/web/src/components/design/phase-3b/merchant-screen.tsx`  | Screen A — merchant menu management inside a static dashboard shell.                       |
| `apps/web/src/components/design/phase-3b/customer-screens.tsx` | Screens C, D, E — guest QR menu, configuration sheet, cart with notes and recommendations. |

**Isolation.** The route lives at `src/app/design/phase-3b/`, deliberately
**outside** the `(merchant)` route group. It therefore never mounts
`SessionProvider`, `RequireAuth`, or `AppShell`, needs no credentials, and
cannot disturb the existing merchant dashboard. Screen A renders inside
`DashboardFrame`, a static visual copy of the dashboard chrome (inert `<span>`
nav items, no links) so the dashboard layout can be reviewed without a session.

Nothing outside `src/app/design/` and `src/components/design/` was modified.

---

## 2. Screens created

### A. Merchant — Menu management

`MerchantMenuPreview` (in `merchant-screen.tsx`)

- Left column: `CategoryPanel` listing **Kopi**, **Non-Kopi**, **Makanan** with a
  computed "N item" count per category.
- Right column: the item table. Each row shows a placeholder image tile, the item
  name, an availability badge (`Tersedia` / `Habis`), an options badge, the
  category, the price, and three actions: **Opsi**, **Tandai habis** /
  **Tandai tersedia**, and an edit (pencil) button.
- The options badge is the merchant-facing signal requested in the brief:
  `5 grup opsi` (with a sliders icon) when the item has groups, otherwise a
  dashed `Tanpa opsi` badge.
- A category filter and an **Item baru** action reveal an inline
  `MenuItemForm`. The same form is reused for editing a row, so the prototype
  exercises the real Phase 3A form component rather than a re-implementation.

| Product           |     Price | Options              |
| ----------------- | --------: | -------------------- |
| Iced Americano    | Rp 18.000 | No                   |
| Caffe Latte       | Rp 25.000 | Yes                  |
| Cappuccino        | Rp 24.000 | Yes (shown sold out) |
| Matcha Latte      | Rp 28.000 | Yes                  |
| Chocolate         | Rp 22.000 | No                   |
| Croissant         | Rp 15.000 | No                   |
| Chocolate Brownie | Rp 18.000 | No                   |
| Cheese Sandwich   | Rp 22.000 | No                   |

### B. Merchant — Variant & modifier editor

`OptionsEditor` (in `options-editor.tsx`)

- Header states the item and its base price, so price deltas are always read in
  context.
- Two explicit sections separate the concepts:
  - **Varian** — choices that change the price, e.g. _Ukuran_, _Suhu_.
  - **Tambahan** — add-ons, e.g. _Susu_, _Level Gula_, _Tambahan_.
- Each group card holds: group name, selection type (**Pilih satu** /
  **Pilih beberapa**), a **Wajib dipilih** switch, min/max steppers (only shown
  for multi-select groups), and a delete action.
- Each option row holds: option name, an `+Rp` additional-price field, an
  **Aktif** switch, and a delete action. A small column header
  (`Opsi` / `Tambahan` / `Aktif`) keeps the rows readable.
- The footer explains the pricing rule and the save action disables itself until
  every group and option has a name.

### C. Customer QR menu — products without options

`CustomerMenuScreen` (in `customer-screens.tsx`)

- Mobile-first guest menu inside a 390 px phone frame: outlet header with the
  table label, horizontally scrollable category chips, and the item list.
- Every row shows image/placeholder, name, description, price, and **exactly one
  primary action**.
- Items with no groups show **Tambah**: one tap adds one unit straight to the
  cart. No modal opens, no note is requested, and no options section is rendered.
- Items with groups show **Pilih Opsi** and a small `N grup opsi` sub-label under
  the price.
- Sold-out items are dimmed and show a disabled **Habis** button.
- **There is no note affordance anywhere on the menu listing** — notes are a
  cart-only concern (§2F).
- A sticky bottom bar summarises item count and cart total and links to the cart.

### D. Customer QR menu — products with options

`ProductSheet` + `ChoiceRow` (in `customer-screens.tsx`)

- Opening **Pilih Opsi** raises a bottom sheet over a dimmed backdrop.
- Each group renders as a list of choice rows with radio (single) or checkbox
  (multiple) indicators; rows show `+Rp …` only when the delta is greater than
  zero.
- Group headers carry a `Wajib` / `Opsional` badge and a right-aligned
  `Pilih satu` / `Maks N` hint.
- Required groups block the primary action: while any required group is unmet the
  action is disabled and an inline message names the missing groups.
- A quantity stepper (1–20) and the primary action show the live total, which
  recalculates on every option or quantity change.
- The sheet contains **no note field**, by design: item notes are managed from
  the cart (§2F). The same sheet is reused when a recommendation in the cart has
  options.

### E. Customer cart

`CartScreen` (in `customer-screens.tsx`)

The cart follows this order:

1. **Cart header** — back affordance, "Keranjang" with the item count, and the
   table label `Meja 12` as a badge on the far right of the same row.
2. **Related menu** — `Mungkin Kamu Juga Suka`, pinned directly beneath the
   header (§2G).

   > Revised during review. The brief listed the related menu as step 5 and
   > placed the table information on its own strip. The table label moved into
   > the header (matching screen C, which also badges `Meja 12`), and the related
   > menu took the freed row so recommendations are visible before the customer
   > edits lines. It keeps its own heading and stays a horizontal, non-wrapping
   > carousel.

3. **Cart item list** — each line shows the item, its options as a
   `·`-separated summary (or `Tanpa opsi`), the line total, a `unit × qty`
   breakdown when quantity is greater than one, that line's own note and its
   edit affordance (§2F), a quantity stepper, and a remove action.
4. **Order-level note** — `Catatan untuk pesanan`, capped at 300 characters
   (§2F).
5. **Subtotal**, 6. **Total**, and 7. the primary **Buat Pesanan** action.

   > Revised during review. The guest checkout reassurance line ("Tidak perlu
   > daftar akun untuk memesan"), which the brief listed as the cart's final
   > element, was removed; the closed checkout block reads as Subtotal → Total →
   > action. The primary action is now `h-12`, matching the `Lihat keranjang`
   > summary bar on screens C and D so the two bottom bars are the same height.

The item list and the order-note section share one scroll area; the related-menu
section is pinned above it and the totals plus primary action are pinned below,
so the primary action is always reachable and the recommendations stay visible.
An empty state is included, and the related menu and order note are hidden while
the cart is empty.

### F. Notes — two separate, non-mergeable types

`LineNote` + `NoteSheet` + `NoteTextarea` (in `customer-screens.tsx`)

- **Item-level note.** Lives on the individual cart line (`CartLine.note`).
  - When the line has no note, a small **Tambah catatan** action is shown.
  - When it does, the note renders as a muted chip under the product
    configuration, with a pencil affordance.
  - Either action opens a lightweight bottom sheet (no inline editing in the
    list), showing the item identity and its option summary, a `0/200` counter,
    `maxLength` 200, and **Simpan**, **Batal**, and — when a note already exists
    — **Hapus catatan**. The sheet shares `SheetShell` with the configuration
    sheet, so both read as the same surface.
- **Order-level note.** A single `orderNote` string for the whole order, rendered
  in its own section titled **Catatan untuk pesanan**, with a `0/300` counter,
  `maxLength` 300, and the brief's placeholder text. This one stays an inline
  textarea: it is a single optional field, so a sheet would add a step without
  adding clarity.
- The two are stored in different pieces of state and are **never merged**: an
  item note can never become an order note and vice versa. Neither one is ever
  modelled as a variant or modifier group, and neither contributes to any total.

### G. Related menu recommendations

`Mungkin Kamu Juga Suka` (inside `CartScreen`)

- Sits in the pinned section directly beneath the cart header.
- One horizontally scrolling row of compact cards. Cards are `shrink-0` inside an
  `overflow-x-auto` row, so they can never wrap into a second row on mobile.
- Each card is a wide two-column row rather than a tall tile: a 48 px thumbnail
  in the left column, and the product name (clamped to two lines), the price, and
  a full-width action stacked in the right column (`w-56`).
- Each card offers one add action: **Tambah** for items without options (adds
  immediately) or **Pilih Opsi** for items with options (opens the same sheet as
  screen D).
- Candidates come from `recommendProducts()` — a flat complementary-category
  lookup, not an algorithm (§5).

---

## 3. UX decisions

| #   | Required rule                                         | How the prototype satisfies it                                                                                                                                                                                |
| --- | ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | Menu listing is clean, one primary action per product | Each row renders exactly one action button; there is no note action anywhere on the listing.                                                                                                                  |
| 2   | No-option products add directly to the cart           | The row renders **Tambah**, calling `onAddLine(product, [], 1, "")`. No sheet state is ever set for these items.                                                                                              |
| 3   | Never force configuration on option-less products     | There is no code path from a group-less item to the sheet; the sheet is only reachable through **Pilih Opsi** or a recommendation that has options.                                                           |
| 4   | Option products open a configuration sheet            | The row renders **Pilih Opsi**, which raises the bottom sheet; mandatory groups must be completed before the primary action enables.                                                                          |
| 5   | Never show an empty options section                   | `ProductSheet` filters inactive options and then drops any group left with zero options.                                                                                                                      |
| 6   | Distinguish products with and without options         | Merchant: `N grup opsi` vs dashed `Tanpa opsi` badge. Customer: **Pilih Opsi** vs **Tambah**, plus the `N grup opsi` sub-label.                                                                               |
| 7   | **No** item-level notes in the configuration sheet    | `ProductSheet` has no note field. This is enforced structurally, not by a flag.                                                                                                                               |
| 8   | Item notes are added/edited **after** adding to cart  | Notes exist only in `CartScreen`: nothing on screens C or D can set one, and `addLine` always stores `note: ""`.                                                                                              |
| 9   | Order-level note is separate from item notes          | `orderNote` is its own state slice and renders in its own section; the two types are never combined.                                                                                                          |
| 10  | Note length limits with counters                      | Item notes `maxLength=200` with `n/200`; order note `maxLength=300` with `n/300`. The cap cannot be bypassed by paste.                                                                                        |
| 11  | Notes belong to the cart item, not the cart           | `note` lives on `CartLine`; the merge signature is `options + note`.                                                                                                                                          |
| 12  | Different options or notes stay separate lines        | `lineSignature()` folds product options **and** the note into the merge key; any difference produces a new line — including when a note is edited in the cart.                                                |
| 13  | Identical options and notes may combine               | A matching signature increments the existing line's quantity instead of appending a row.                                                                                                                      |
| 14  | Recommendations encourage complementary products      | `recommendProducts()` maps the cart's categories to complementary ones (kopi ⇄ makanan, etc.) and excludes anything already in the cart, sold out, or inactive.                                               |
| 15  | Recommendation cards never wrap                       | The carousel is a single `flex` row with `overflow-x-auto` and `shrink-0` cards, so it scrolls horizontally on every viewport.                                                                                |
| 16  | Cart totals update immediately                        | Adding from a recommendation or the menu writes straight into the shared cart state; Subtotal, Total, and the summary line under C–E recompute on the same render.                                            |
| 17  | Customer ordering requires no authentication          | The customer screens are pure presentational components fed mock data; the route is outside `(merchant)` and mounts no auth provider.                                                                         |
| 18  | Customer interface is mobile-first                    | Screens C–E are designed at a 390 px viewport with touch-sized controls, a bottom sheet, and a pinned checkout block.                                                                                         |
| 19  | Indonesian Rupiah formatting                          | All money uses the existing `formatCurrency` helper (`Intl.NumberFormat("id-ID", …IDR…)`) and tabular numerals.                                                                                               |
| 20  | Realistic coffee shop content                         | The menu, categories, option groups, and prices are the brief's sample data extended with three extra café items (§6).                                                                                        |
| 21  | Related menu placement (revised in review)            | Moved from below the item list to the pinned section under the header; the table label moved to the header's right edge as a `Meja 12` badge, so recommendations are visible before the customer edits lines. |
| 22  | Item-note editing uses a bottom sheet                 | **Tambah catatan** / the note chip open `NoteSheet` (shared `SheetShell`) rather than expanding the row, keeping cart line heights stable.                                                                    |
| 23  | Recommendation cards are wide, not tall               | Each card is a two-column row (thumbnail left, name/price/action right) at `w-56`, so the carousel adds height slowly and shows more product per pixel.                                                       |
| 24  | Bottom bars share one height                          | The **Lihat keranjang** summary bar (C, D) and the **Buat Pesanan** action (E) are both `h-12`, so the primary bottom bar keeps a constant height through the flow.                                           |

Additional decisions:

- **One price source.** Every option carries an integer-IDR **delta** applied to
  the item's base price, so the item price is never duplicated across options.
- **Two groups, one model.** Variants and modifiers share a single `OptionGroup`
  shape and differ only by a `kind` discriminator, which keeps the editor
  consistent while the UI still presents them as separate concepts.
- **Invalid rules are impossible by construction.** Changing a group to
  single-select forces exactly one selection; making a group required forces a
  minimum of one; a multi-select maximum is clamped so it can never exceed the
  number of options or fall below the minimum.
- **Inline note editing over a second sheet.** Editing a note expands in place in
  the cart line, so the customer keeps the product and its price in view while
  typing — no additional overlay, focus trap, or scroll lock.
- **Reuse over re-invention.** Screen A imports the real `MenuItemForm` and the
  real `Badge`/`Button`/`Card`/`Input` primitives and follows the existing
  `DESIGN-SYSTEM.md` guidance (restrained surfaces, one accent, tabular prices,
  no decorative glass). Only the four primitives in `primitives.tsx` are new,
  because the shadcn set has no segmented control, switch, stepper, or phone
  frame — adding them avoided a new dependency.

---

## 4. Interaction behaviour

All state is local React state in `page.tsx`; there is no persistence.

| Interaction                    | Behaviour                                                                                                                                                               |
| ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Filter by category (A)         | Filter select narrows the item list; the category panel counts stay based on the full menu.                                                                             |
| Create item (A)                | **Item baru** reveals an inline `MenuItemForm`; submitting appends the item to the list.                                                                                |
| Edit item (A)                  | The pencil swaps the row for the same form pre-filled with the item; submitting replaces it.                                                                            |
| Toggle availability (A)        | **Tandai habis** / **Tandai tersedia** flips the badge and immediately dims the item on the customer menu.                                                              |
| Open options editor (A)        | **Opsi** opens the editor in a modal dialog.                                                                                                                            |
| Close options editor           | Backdrop click, the `X`/`Batal` action, or `Escape` closes it without saving.                                                                                           |
| Edit groups (B)                | Add or remove variant groups and modifier groups; rename groups inline.                                                                                                 |
| Edit options (B)               | Add or remove options, rename them, change the `+Rp` delta, and toggle **Aktif**.                                                                                       |
| Change selection rules (B)     | Switch between single and multiple select, toggle required, and step min/max for multi-select groups.                                                                   |
| Save options (B, A)            | **Simpan pengaturan** writes the draft back into the menu state, so the customer screens reflect the change. Saving is blocked while any group or option name is blank. |
| Browse menu categories (C)     | Category chips filter the list to **Semua**, **Kopi**, **Non-Kopi**, or **Makanan**.                                                                                    |
| Add an option-less product (C) | **Tambah** adds one unit with no options and no note, in a single tap.                                                                                                  |
| Open configuration (C, E)      | **Pilih Opsi** (menu row or recommendation card) raises the configuration sheet.                                                                                        |
| Choose options (D)             | Selecting a single-select choice replaces the group's selection; multi-select choices toggle and stop at the maximum.                                                   |
| Required validation (D)        | The primary action stays disabled and an inline message lists the unmet required groups until they are chosen.                                                          |
| Live total (D)                 | The action label recalculates as `(base + Σ deltas) × quantity` on every change.                                                                                        |
| Add a note to a cart item (E)  | **Tambah catatan** opens the note bottom sheet; **Simpan** stores the trimmed value on that line only.                                                                  |
| Edit a note (E)                | Tapping the note chip reopens the sheet pre-filled; **Simpan** updates it, **Batal** discards.                                                                          |
| Remove a note (E)              | **Hapus catatan** (in the sheet) clears the line's note, so the chip collapses back to **Tambah catatan**.                                                              |
| Note length limits (E)         | Item notes cap at `maxLength=200` with a live `n/200` counter; the order note caps at 300 with `n/300`.                                                                 |
| Empty or whitespace note       | The value is trimmed before it is stored, so a blank note is equivalent to no note and renders nothing.                                                                 |
| Cart merging                   | A new line is merged into an existing line only when the product, the full set of chosen options, **and** the note all match; otherwise it becomes a separate line.     |
| Edit note causes a collision   | Saving the same note on a line that becomes identical to another line merges the two quantities (same merge rule, applied on edit).                                     |
| Order-level note (E)           | Typed into its own section; it never affects any line and is never merged with item notes.                                                                              |
| Recommendation add (E)         | **Tambah** adds the product immediately; **Pilih Opsi** opens the sheet. Subtotal, Total, and the pinned block update on the same render.                               |
| Recommendation carousel (E)    | Scrolls horizontally within the pinned top section; it never wraps into a second row and never grows taller than one card.                                              |
| Cart quantity / remove (E)     | The stepper updates the line quantity (1–20) and the trash action removes the line; totals and the summary line under C–E update live.                                  |

---

## 5. Mock data structure

`mock-data.ts` is the single source of truth for the prototype.

**Types**

```ts
type OptionKind = "VARIANT" | "MODIFIER";
type SelectionType = "SINGLE" | "MULTIPLE";

type MenuOption = { id; name; priceDeltaAmount; isActive };
type OptionGroup = {
  id;
  kind;
  name;
  selectionType;
  isRequired;
  minSelect;
  maxSelect;
  options: MenuOption[];
};
type MenuProduct = {
  id;
  categoryId;
  name;
  description;
  priceAmount;
  imageUrl;
  isAvailable;
  isActive;
  groups: OptionGroup[];
};
const MAX_ITEM_NOTE_LENGTH = 200;
const MAX_ORDER_NOTE_LENGTH = 300;
type CartLine = {
  id;
  productId;
  name;
  imageUrl;
  quantity;
  basePriceAmount;
  options: CartOption[]; // { groupName, optionName, priceDeltaAmount }
  note: string; // free text for this line only; "" means "no note"
};
```

The order-level note is not part of `CartLine`: it is a single `string` held
alongside the cart in `page.tsx`, which is what keeps the two note types from
ever being merged.

**Sample option groups**

| Group      | Kind     | Selection | Required | Options (delta)                                         |
| ---------- | -------- | --------- | -------- | ------------------------------------------------------- |
| Ukuran     | VARIANT  | single    | yes      | Regular (0), Large (+5.000)                             |
| Suhu       | VARIANT  | single    | yes      | Hot (0), Iced (0)                                       |
| Susu       | MODIFIER | single    | yes      | Fresh Milk (0), Oat Milk (+7.000), Almond Milk (+8.000) |
| Level Gula | MODIFIER | single    | yes      | Normal (0), Less Sugar (0), No Sugar (0)                |
| Tambahan   | MODIFIER | multiple  | no       | Extra Shot (+8.000), Vanilla Syrup (+5.000) — max 2     |

**Helpers**

- `newId(prefix)` — id generator for rows created inside the prototype.
- `categoryName(id)` — category label lookup.
- `defaultSelection(product)` — preselects the first active option of every
  required single-select group, so the sheet opens valid in the common case.
- `selectionDelta(groups, selectedIds)` — sums the deltas of the selected options.
- `selectedOptionDetails(groups, selectedIds)` — maps a selection to the
  `{ groupName, optionName, priceDeltaAmount }` records stored on a cart line.
- `lineUnitPrice`, `lineTotal`, `cartTotal`, `cartCount` — price and count maths.
- `recommendProducts(products, lines)` — the mock recommender. It collects the
  complementary categories of every category present in the cart via a flat
  `COMPLEMENTS` lookup (`kopi → makanan, non-kopi`; `non-kopi → makanan, kopi`;
  `makanan → kopi, non-kopi`), then keeps products that are available, active,
  in one of those categories, and **not** already in the cart. An empty cart
  yields no suggestions.

**Pricing rule**

```
unit price = item priceAmount + Σ (selected option priceDeltaAmount)
line total = unit price × quantity
cart total = Σ line totals
```

All amounts are integers in rupiah; no floating-point money is used. Neither note
type contributes to any of these amounts, and `recommendProducts` does not read
price at all.

`SAMPLE_CART` seeds two lines so screen E demonstrates notes on both item types
and reproduces the brief's own example:

| Line           | Configuration                                            | Note                        |
| -------------- | -------------------------------------------------------- | --------------------------- |
| Iced Americano | no options, qty 2                                        | "Jangan terlalu banyak es." |
| Caffe Latte    | Large · Iced · Oat Milk · Less Sugar · Extra Shot, qty 1 | "Tolong buat lebih strong." |

With this cart the recommender returns the complementary Matcha Latte, Chocolate,
Croissant, Chocolate Brownie, and Cheese Sandwich — Cappuccino is excluded
because it is sold out. The order-level note starts empty so the placeholder and
the `0/300` counter are visible on first load.

---

## 6. Design assumptions

1. **Price deltas, not absolute option prices.** Options carry an additive delta
   over the item price. **This now matches the proposed Phase 3B model (ADR-020,
   P2 delta):** `Final Unit Price = Base Item Price + Σ(delta varian terpilih) +
   Σ(delta modifier terpilih)`, so the prototype's total calculation already
   reflects the intended contract. (The initial "absolute variant price"
   recommendation was revised to delta explicitly, not silently.)
2. **Caffe Latte uses the brief's sample option set.** Ukuran, Suhu, Susu, Level
   Gula, and Tambahan are attached to the Caffe Latte shown in screen D;
   Matcha Latte and Cappuccino reuse the same groups.
3. **Almond Milk pricing.** The brief lists Almond Milk without a price; the
   prototype assumes **+Rp 8.000** to demonstrate a third price point in a
   single-select group.
4. **Required by default.** Every single-select variant/modifier group is
   required, matching the brief's "required selections must be completed"
   expectation for Size/Temperature/Milk/Sugar. **Tambahan** is the optional
   multi-select example.
5. **Extra catalogue items.** Cappuccino, Chocolate Brownie, and Cheese Sandwich
   were added beyond the brief's five-row example: Cappuccino gives the sold-out
   state a home, and the two desserts/sandwiches make the recommendation
   carousel meaningful for a coffee-led cart. Cappuccino is intentionally marked
   sold out so the `Habis` state is visible in the review.
6. **Single outlet.** The prototype represents one outlet ("Kopi Senja", Meja
   12). Outlet-scoped pricing and availability are therefore not exercised.
7. **Fixed review canvas.** Customer screens render at a fixed 390 × 600 px frame
   and the merchant shell at a fixed `min-h-[720px]` so the layout is stable for
   review; real responsive behaviour is a Phase 3A concern already in place.
8. **Placeholder imagery.** Because image assets were excluded from this brief,
   the item image slot renders the existing placeholder tile. The slot and the
   `imageUrl` field are kept so the prototype maps 1:1 onto the Phase 3A
   `MenuItem` contract.
9. **Notes are a cart-only concept.** The brief is explicit that the menu listing
   carries no note action and the configuration sheet contains no note field, so
   both screens are note-free; `addLine` seeds `note: ""` and the only place a
   note can be created is the cart.
10. **Item notes use a bottom sheet.** The brief allows a modal, a bottom sheet, or
    an inline textarea for editing an item note. The prototype uses a bottom
    sheet so the cart list keeps a constant line height while notes are edited,
    and so the note editor reads as the same surface as the configuration sheet.
    The order note stays inline because it is a single optional field.
11. **Recommendations require a non-empty cart.** Candidates are derived from the
    categories already in the cart, so an empty cart shows no recommendations —
    matching the brief, which scopes this section to the cart.
12. **The order note starts empty.** No sample order note is seeded, so the
    reviewer sees the placeholder and the empty counter state first.
13. **Notes are customer-only.** The brief covers capture at ordering time only,
    so screens A and B contain no note UI: merchants can neither pre-fill nor
    edit a line note.

---

## 7. Unresolved design decisions

These need a decision during review; the prototype picks a default for each.

1. **One unified option-group model or two separate entities?** The prototype
   uses a single `OptionGroup` with a `kind` discriminator. **Resolved at schema
   level (ADR-020, Proposed):** the database uses separate `variant_groups` →
   `menu_item_variants` and `modifier_groups` → `modifiers` tables; the UI keeps
   a single option-group concept with a `kind` discriminator over both.
2. **Variant pricing semantics.** **Resolved (ADR-020, P2 delta):** additive
   delta (as prototyped), applied over the item base price —
   `Final Unit Price = Base + Σ(delta varian) + Σ(delta modifier)`. All deltas
   are non-negative and the final price is computed server-side. Absolute
   per-size pricing is not adopted. Multiple variant groups (e.g. Size,
   Temperature) are supported.
3. **min/max for single-select groups.** The prototype forces exactly one. The
   brief mentions min/max generally, so confirm single-select groups should
   never expose min/max in the merchant UI.
4. **Sold-out option values.** Currently an inactive option simply disappears
   from the sheet. Decide whether it should instead render as a disabled row so
   customers understand why a value is missing.
5. **Group reuse.** Option groups are per item in the prototype. Decide whether
   merchants need reusable/shared groups (e.g. one "Susu" definition across all
   drinks) — this materially affects the data model.
6. **Re-configuring a cart line.** Editing an existing configured line's options
   is not implemented; confirm whether tapping a cart line should reopen the
   configuration sheet. (Notes, by contrast, are fully editable in the cart.)
7. **Carried-over note on quantity change.** Increasing a line's quantity keeps
   its single note attached to the whole line. Confirm that is right, or whether
   a note should fork the line when the quantity changes.
8. **`kind` labelling.** The UI says **Varian** / **Tambahan**. Confirm the final
   merchant-facing terminology (and Indonesian English-mixing policy).
9. **Maximum extras cap.** `Maks 2` is a mock value. Decide whether the merchant
   needs a hard system cap and whether it should default to the option count.
10. **Note visibility downstream.** The brief defines capture only. Decide
    whether item and order notes reach the merchant order ticket, the kitchen
    view, and receipts — and whether a long note is truncated anywhere.
11. **Note length is not configurable.** 200 (item) and 300 (order) characters
    are hard-coded from the brief. Confirm they stay system constants rather than
    per-outlet settings.
12. **Merging noted lines.** Lines merge only when options _and_ note match. That
    is lossless today, but confirm merging should not simply be disabled for any
    line carrying a note (e.g. to keep a 1:1 line-to-request mapping).
13. **Recommendation source.** The prototype hard-codes complementary category
    pairs. Confirm the product direction: keep it rule-based, make it
    merchant-configurable, or replace it with a real recommender later.
14. **Recommendation cap.** Every eligible complementary product is shown, with no
    maximum. Decide whether the carousel should cap the count (e.g. 6) and how it
    should be ordered.
15. **Empty-cart recommendations.** With no categories in the cart there is
    nothing to derive from, so the section hides. Confirm whether an empty cart
    should instead show a curated "popular items" list.
16. **Pinned top section height.** The related menu is pinned above the item list
    so it stays visible, which costs the list roughly a third of the frame in the
    600 px review canvas. Confirm on a real handset whether it should instead
    collapse after the customer scrolls the list.
17. **Order-note placement on scroll.** The order note sits in the scroll area
    above the pinned totals, exactly as the brief orders the sections. Confirm it
    should not be pulled into the pinned block.
18. **Route lifetime.** `/design/phase-3b` is a throwaway review route; confirm it
    should be deleted once Phase 3B ships, rather than kept as living
    documentation.

---

## 8. How to run and preview

```bash
cd apps/web
npm install          # first run only
npm run dev
```

Then open:

```
http://localhost:3000/design/phase-3b
```

The page is a single review board with anchor navigation:

- **A · Menu management** — dashboard frame, item table, options badges, actions.
- **B · Editor opsi** — the variant & modifier editor rendered inline.
- **C–E · Menu pelanggan** — three phone frames:
  - **C** the menu listing (option-less rows show only **Tambah**, option rows
    show **Pilih Opsi**; no note affordance anywhere);
  - **D** the configuration sheet, pre-opened for Caffe Latte, with no note field;
  - **E** the cart, with the `Meja 12` badge in the header, the **Mungkin Kamu
    Juga Suka** carousel pinned beneath it, per-item notes (edited in a bottom
    sheet), the order-level note, and the pinned Subtotal/Total/**Buat Pesanan**
    block.
- **Aturan UX** — the mandatory rules mapped to their implementation.

Screen E keeps the related menu pinned under the header, scrolls only the item
list and the order-note section, and keeps the totals pinned at the bottom.

Quality gates used while building the prototype (all passing):

```bash
npm run lint
npm run typecheck
npm run format:check
```

No backend, database, or API process is required — the page runs entirely on
mock data.

---

## 9. Files created

| File                                                           | Lines of responsibility                                               |
| -------------------------------------------------------------- | --------------------------------------------------------------------- |
| `apps/web/src/app/design/phase-3b/page.tsx`                    | Review board, live menu/cart/order-note state, recommendation wiring. |
| `apps/web/src/components/design/phase-3b/mock-data.ts`         | Types, sample data, pricing + recommendation helpers.                 |
| `apps/web/src/components/design/phase-3b/primitives.tsx`       | `PhoneFrame`, `SegmentedControl`, `Switch`, `Stepper`.                |
| `apps/web/src/components/design/phase-3b/options-editor.tsx`   | Screen B editor.                                                      |
| `apps/web/src/components/design/phase-3b/merchant-screen.tsx`  | Screen A + static `DashboardFrame`.                                   |
| `apps/web/src/components/design/phase-3b/customer-screens.tsx` | Screens C, D, E — menu, configuration sheet, cart, notes, carousel.   |

**Existing files modified:** none. The prototype adds two new directories under
`apps/web/src/` (`app/design/`, `components/design/`) and touches no existing
module. Removing those two directories fully reverts the prototype.

---

## 10. Out of scope

Not implemented and not started: Phase 3B backend, database migrations, API
contract changes to `menu_items` or new option endpoints, authentication or
authorization changes, real customer ordering/checkout, payment processing,
persistence, and any commit or push.

**Next step:** review the prototype at `/design/phase-3b` and resolve §7 before
Phase 3B implementation begins.
