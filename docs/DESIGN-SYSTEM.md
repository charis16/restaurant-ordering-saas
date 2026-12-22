# Design System & Interaction Guidelines

**Design direction:** Apple-inspired interface principles for a restaurant ordering SaaS.  
**Status:** Accepted as the visual/interaction direction. Exact brand colors and final visual tokens remain configurable.

This document translates the supplied Apple Design reference into practical web product rules. It is not a request to copy Apple's UI, trademarks, icons, or proprietary assets.

## 1. Design intent

The product should feel:
- Calm, refined, clear, and trustworthy.
- Responsive and tactile rather than static.
- Premium without sacrificing ordering speed.
- Simple in the common path, with advanced controls kept out of the way.

Use Apple's principles of Purpose, Agency, Responsibility, Familiarity, Flexibility, Simplicity, Craft, and Delight as review criteria.

## 2. Visual language

### Layout
- Use generous but purposeful whitespace.
- Establish a clear hierarchy between page title, section title, body, metadata, and actions.
- Keep customer ordering screens focused on menu discovery and checkout.
- Keep merchant dashboard information dense enough for operations, but avoid clutter.
- Use consistent alignment and spacing; related controls should be grouped together.
- Avoid decorative elements that compete with menu items, order status, or primary actions.

### Surfaces and depth
- Use restrained surface layering: page background, content surface, and floating/overlay surface.
- Glass/translucent material may be used for floating navigation, sticky toolbars, and sheets when it improves context.
- Use `backdrop-filter` only where content visibly scrolls underneath a floating surface.
- Never place translucent surfaces over other translucent surfaces if it harms legibility.
- Provide solid/opaque fallback for reduced-transparency preferences and unsupported browsers.
- Use shadows to communicate elevation and separation, not as decoration on every card.

### Color
- Establish semantic tokens for background, surface, elevated surface, text, muted text, border, primary, success, warning, and danger.
- Use a restrained neutral base with one brand accent.
- Reserve semantic colors for status and feedback.
- Ensure text and controls meet WCAG contrast expectations.
- Do not invent a final brand palette until product owner approves it.

### Typography
- Prefer the platform system font stack for a native, legible feel unless a brand font is selected.
- Use size, weight, line-height, and tracking together to establish hierarchy.
- Large headings: tighter tracking and compact line-height.
- Body text: near-normal tracking and comfortable line-height.
- Use `rem`/`em` for scalable typography and spacing.
- Use tabular numerals for prices, quantities, and order numbers where useful.
- Do not use tiny low-contrast text for important price or order information.

## 3. Motion and interaction

### Core rules
- Feedback begins immediately on pointer/touch down where appropriate.
- Interactions should track user input continuously.
- Gesture-driven elements must be interruptible and reversible.
- Animate from the current visible state, not an assumed target state.
- Prefer spring-like motion for touch-driven sheets and draggable elements.
- Default to restrained, critically damped motion; bounce only when momentum makes it meaningful.
- Use transform and opacity for most animation; avoid layout-heavy animation.
- Do not add animation just to make a screen feel busy.

### Suggested motion behavior
- Button press: subtle scale/opacity response, approximately 100ms feedback.
- Popover/menu: emerge from the trigger's spatial origin.
- Sheet/drawer: same path on enter and exit; user can dismiss or reverse while moving.
- Cart update: immediate count/total feedback; avoid delaying the action.
- Order status: clear state transition with restrained visual feedback.
- Toast: brief and non-blocking; do not hide critical errors too quickly.

### Motion implementation
- Use the existing project motion library if one is already installed.
- If no library exists and complex gesture motion is required, evaluate Motion (formerly Framer Motion) before adding it.
- Do not add a motion dependency for simple hover/press feedback that CSS can handle.
- Avoid fixed-duration keyframes for interactions that must be interrupted or dragged.
- Respect `prefers-reduced-motion: reduce`; replace large movement with subtle opacity/color feedback.
- Respect `prefers-reduced-transparency: reduce`; use more opaque surfaces and remove blur.
- Respect `prefers-contrast: more`; strengthen borders and surface contrast.

## 4. Customer ordering experience

Customer is usually on a phone and wants to order quickly.

### Menu
- Make outlet identity and table context visible without dominating the screen.
- Menu categories should be easy to scan and navigate.
- Menu cards should prioritize food image, item name, and price.
- Keep availability clear.
- Use a compact sticky cart summary only when it does not obscure content.
- Avoid excessive glass effects over food imagery.

### Item detail
- Show a clear food image, name, description, price, quantity, and primary add action.
- The add action must provide immediate feedback.
- Use a bottom sheet only when it is easier than navigating to a separate page.
- If a sheet is used, it must be dismissible and interruptible.

### Cart and checkout
- Make quantity changes immediate.
- Keep total and payment choice easy to understand.
- Avoid surprise fees; show only fees approved in product rules.
- Prevent duplicate submission while still showing immediate press feedback.
- Use clear success/error feedback.

### Order status
- Use readable status labels and a clear progression.
- Display order status and payment status separately.
- Do not rely on color alone; include text and/or icon.

## 5. Merchant dashboard experience

Merchant users need clarity and speed over decorative minimalism.

- Use a stable navigation structure and predictable page locations.
- Make pending/new orders easy to identify.
- Use clear status labels and explicit action names.
- Keep order number, table, time, items, and payment state easy to scan.
- Use confirmation only for genuinely destructive or irreversible actions.
- Support keyboard navigation and visible focus.
- Prefer data tables/lists over oversized cards when operational density matters.
- Keep floating glass surfaces limited to toolbars or contextual overlays, not dense data grids.

## 6. Component behavior standards

### Buttons
- Primary action must be visually distinct.
- Press feedback should be immediate.
- Disabled state must be visually and semantically disabled.
- Do not use vague labels such as "Submit" when a specific action is clearer.

### Sheets and dialogs
- Use a sheet for contextual, short tasks on mobile where appropriate.
- Use dialogs for focused confirmation or short forms.
- Keep dismissal behavior predictable.
- Destructive actions need clear wording and a confirmation only when irreversible.

### Navigation
- Navigation labels must describe destinations.
- Active location must be clear.
- Enter and exit transitions should follow spatially consistent paths.

### Forms
- Validate inline when possible.
- Keep labels visible.
- Explain errors in plain language.
- Preserve user input after recoverable errors.

### Feedback
Provide four distinct feedback types:
- Status: what is happening now.
- Completion: what succeeded.
- Warning: what may go wrong.
- Error: what failed and how to recover.

## 7. Accessibility and platform adaptation

- Mobile: touch-first, clear tap targets, minimal precision gestures.
- Desktop: keyboard and pointer workflows, efficient operational tables.
- Do not make a gesture the only way to perform an action; provide a visible control too.
- Respect reduced motion, reduced transparency, and increased contrast preferences.
- Keep focus visible and logical.
- Do not communicate state by color alone.
- Ensure text can scale without breaking layout.

## 8. Design review checklist

Before calling a screen complete, verify:
- [ ] The primary task is obvious within a few seconds.
- [ ] Every visible element has a purpose.
- [ ] The layout is responsive and has no horizontal overflow.
- [ ] Typography hierarchy is consistent.
- [ ] Price, order, and status information are easy to read.
- [ ] Press feedback is immediate.
- [ ] Motion is restrained and interruptible where appropriate.
- [ ] Enter/exit paths are spatially consistent.
- [ ] Reduced-motion and reduced-transparency preferences are respected.
- [ ] Loading, empty, error, and success states exist.
- [ ] Keyboard focus and contrast are usable.
- [ ] The screen does not sacrifice task speed for visual effects.

## 9. Explicit anti-patterns

Do not:
- Put blur/glass on every card or surface.
- Use large animated backgrounds or constant looping motion.
- Animate every element on page load.
- Use spring bounce for ordinary navigation or static content.
- Hide core actions behind gestures.
- Use low-contrast gray text for important information.
- Add ornamental gradients, shadows, and borders without hierarchy purpose.
- Copy Apple's interface or assets literally.
