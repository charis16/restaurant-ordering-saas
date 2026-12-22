# UI/UX Specification

**Visual direction:** Apple-inspired design principles. See `DESIGN-SYSTEM.md` for binding visual and interaction rules. All screens in this document must follow that design system.



## 1. UX principles

- Customer-first mobile experience.
- Customer dapat memahami menu, cart, total, dan status tanpa onboarding panjang.
- Merchant dashboard mengutamakan kecepatan operasional.
- UI sederhana dan konsisten; jangan membuat pola visual baru di setiap halaman.
- Hindari meniru persis desain/brand pihak lain.

## 2. Customer sitemap

```text
QR Entry
 ├── Invalid QR
 └── Menu
      ├── Category filter
      ├── Menu item detail
      ├── Cart
      ├── Checkout
      ├── Order confirmation
      └── Order status
```

## 3. Merchant sitemap

```text
Login
 └── Dashboard
      ├── Overview
      ├── Orders
      │    └── Order detail
      ├── Menu
      │    ├── Categories
      │    └── Menu item create/edit
      ├── Tables & QR
      ├── Outlets
      ├── Staff & access (minimum)
      └── Settings
```

## 4. Customer screens

### Menu page
- Outlet name and table label.
- Category navigation.
- Menu item image, name, short description, price.
- Availability indicator.
- Cart summary sticky on mobile where appropriate.
- Loading, empty, and error states.

### Item detail
- Image, name, description, price.
- Quantity selector.
- Notes field only if enabled.
- Add-to-cart action.
- Do not show options/modifiers until implemented.

### Cart
- Item list, quantity controls, notes.
- Subtotal and any approved fee breakdown.
- Clear action to remove an item.
- Checkout CTA disabled when cart empty.

### Checkout
- Table context visible.
- Order summary and final total.
- Payment method: cash at cashier or online QRIS only when enabled.
- Explicit submit button and loading/duplicate-submit protection.

### Order confirmation/status
- Order number.
- Item summary and total.
- Order lifecycle status.
- Payment lifecycle status displayed separately.
- Instructions for cashier/online payment.

## 5. Merchant screens

### Dashboard
- Today order count and basic sales summary (only if paid/recognized logic is defined).
- Pending orders.
- Quick links to orders/menu/tables.
- Avoid charts until meaningful data exists.

### Orders
- Filter by status/date.
- Clear table label and order number.
- New/pending orders visually distinct.
- Detail panel shows item snapshots, notes, total, payment status.
- Transition actions only when valid.

### Menu management
- Category list.
- Item form: name, description, price, category, image, availability.
- Server-side validation messages.
- Confirm destructive/deactivation actions.

### Tables & QR
- Table number/name and active state.
- Generate/regenerate QR.
- Explain that regenerating QR invalidates old code.
- Print/download QR layout should include outlet/table label.

## 6. Shared component inventory

- App shell, sidebar, topbar.
- Button, input, textarea, select, dialog, dropdown.
- Status badge.
- Data table, pagination, empty state.
- Toast/alert.
- Skeleton/loading state.
- Confirm dialog.
- Money formatter and date/time formatter.

Use shadcn/ui primitives where appropriate; do not build a parallel component library.

## 7. Design tokens

Define tokens centrally:
- Brand primary and semantic colors.
- Typography scale.
- Spacing scale.
- Radius and shadows.
- Breakpoints.
- Focus ring and disabled states.

Do not hardcode slightly different colors/spacing in individual pages.

## 8. UX states required

Every data screen must define:
- Initial loading.
- Empty.
- Success.
- Error/retry.
- Permission denied.
- Offline/network interruption where relevant.
- Form validation.
- Pending submission.

## 9. Responsive behavior

- Customer: mobile-first; support common phone widths.
- Merchant: desktop-first but usable on tablet.
- Avoid horizontal overflow.
- Use accessible tap targets.
- Test sticky cart and bottom actions against mobile browser safe areas.
