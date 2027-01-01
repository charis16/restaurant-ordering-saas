import type { MenuItemOptionGroup, MenuItemOptions } from "@/lib/api/types";

/**
 * The selection rules every surface that configures a menu item shares
 * (ADR-020): the guest sheet, the merchant option editor's preview and the
 * cashier's till all resolve a line's options the same way, so the price shown
 * is always the price the server recomputes.
 */

/** Drops inactive options, then any group left without a choice. */
export function activeGroups(options: MenuItemOptions): MenuItemOptionGroup[] {
  return [...options.variants, ...options.modifiers]
    .map((group) => ({
      ...group,
      options: group.options.filter((option) => option.isActive),
    }))
    .filter((group) => group.options.length > 0);
}

/** Preselects the first option of every required single-select group. */
export function defaultSelection(groups: MenuItemOptionGroup[]): string[] {
  const selected: string[] = [];
  for (const group of groups) {
    const first = group.options[0];
    if (group.isRequired && group.selectionType === "SINGLE" && first) {
      selected.push(first.id);
    }
  }
  return selected;
}

/** How many of a group's options the current selection holds. */
export function countIn(
  group: MenuItemOptionGroup,
  selected: string[],
): number {
  return group.options.filter((option) => selected.includes(option.id)).length;
}

/** The total price delta of a selection, added to the item's base price. */
export function selectionDelta(
  groups: MenuItemOptionGroup[],
  selected: string[],
): number {
  let total = 0;
  for (const group of groups) {
    for (const option of group.options) {
      if (selected.includes(option.id)) total += option.priceDeltaAmount;
    }
  }
  return total;
}
