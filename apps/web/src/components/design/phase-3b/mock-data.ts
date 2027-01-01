/**
 * Design-preview mock data for Phase 3B (Menu Variants & Modifiers).
 *
 * This module is intentionally isolated from the real catalog API and contains
 * no network calls. It exists only to render the UI/UX design preview for the
 * coffee-shop menu-options experience (docs/PHASE-3B-UI-DESIGN.md).
 */

export type OptionKind = "VARIANT" | "MODIFIER";
export type SelectionType = "SINGLE" | "MULTIPLE";

export type MenuOption = {
  id: string;
  name: string;
  priceDeltaAmount: number;
  isActive: boolean;
};

export type OptionGroup = {
  id: string;
  kind: OptionKind;
  name: string;
  selectionType: SelectionType;
  isRequired: boolean;
  minSelect: number;
  maxSelect: number;
  options: MenuOption[];
};

export type MenuCategory = { id: string; name: string };

export type MenuProduct = {
  id: string;
  categoryId: string;
  name: string;
  description: string;
  priceAmount: number;
  imageUrl: string;
  isAvailable: boolean;
  isActive: boolean;
  groups: OptionGroup[];
};

export type CartOption = {
  groupName: string;
  optionName: string;
  priceDeltaAmount: number;
};

/** Maximum length of the free-text note attached to a single cart item. */
export const MAX_ITEM_NOTE_LENGTH = 200;

/** Maximum length of the free-text note attached to the whole order. */
export const MAX_ORDER_NOTE_LENGTH = 300;

export type CartLine = {
  id: string;
  productId: string;
  name: string;
  imageUrl: string;
  quantity: number;
  basePriceAmount: number;
  options: CartOption[];
  /**
   * Free-text note for this line only. Empty string means "no note". Never
   * merged with the order-level note — they are two separate note types.
   */
  note: string;
};

/** Local id generator for rows the reviewer creates inside the preview. */
export function newId(prefix: string): string {
  return `${prefix}-${Math.random().toString(36).slice(2, 9)}`;
}

export const OUTLET = {
  id: "outlet-kopi-senja",
  name: "Kopi Senja",
  tagline: "Coffee & Kitchen",
  tableLabel: "Meja 12",
};

export const CATEGORIES: MenuCategory[] = [
  { id: "kopi", name: "Kopi" },
  { id: "non-kopi", name: "Non-Kopi" },
  { id: "makanan", name: "Makanan" },
];

export function option(
  id: string,
  name: string,
  priceDeltaAmount: number,
  isActive = true,
): MenuOption {
  return { id, name, priceDeltaAmount, isActive };
}

const SIZE_GROUP = (): OptionGroup => ({
  id: "g-size",
  kind: "VARIANT",
  name: "Ukuran",
  selectionType: "SINGLE",
  isRequired: true,
  minSelect: 1,
  maxSelect: 1,
  options: [
    option("o-size-regular", "Regular", 0),
    option("o-size-large", "Large", 5000),
  ],
});

const TEMP_GROUP = (): OptionGroup => ({
  id: "g-temp",
  kind: "VARIANT",
  name: "Suhu",
  selectionType: "SINGLE",
  isRequired: true,
  minSelect: 1,
  maxSelect: 1,
  options: [option("o-temp-hot", "Hot", 0), option("o-temp-iced", "Iced", 0)],
});

const MILK_GROUP = (): OptionGroup => ({
  id: "g-milk",
  kind: "MODIFIER",
  name: "Susu",
  selectionType: "SINGLE",
  isRequired: true,
  minSelect: 1,
  maxSelect: 1,
  options: [
    option("o-milk-fresh", "Fresh Milk", 0),
    option("o-milk-oat", "Oat Milk", 7000),
    option("o-milk-almond", "Almond Milk", 8000),
  ],
});

const SUGAR_GROUP = (): OptionGroup => ({
  id: "g-sugar",
  kind: "MODIFIER",
  name: "Level Gula",
  selectionType: "SINGLE",
  isRequired: true,
  minSelect: 1,
  maxSelect: 1,
  options: [
    option("o-sugar-normal", "Normal", 0),
    option("o-sugar-less", "Less Sugar", 0),
    option("o-sugar-none", "No Sugar", 0),
  ],
});

const EXTRAS_GROUP = (): OptionGroup => ({
  id: "g-extras",
  kind: "MODIFIER",
  name: "Tambahan",
  selectionType: "MULTIPLE",
  isRequired: false,
  minSelect: 0,
  maxSelect: 2,
  options: [
    option("o-extra-shot", "Extra Shot", 8000),
    option("o-extra-vanilla", "Vanilla Syrup", 5000),
  ],
});

/**
 * Sample menu for the prototype. Product imagery is intentionally omitted —
 * the screens fall back to the built-in placeholder tile, so the prototype
 * needs no image assets. This mirrors `MenuItem.imageUrl` being absent.
 */
export const PRODUCTS: MenuProduct[] = [
  {
    id: "p-americano",
    categoryId: "kopi",
    name: "Iced Americano",
    description: "Espresso dengan air dingin dan es batu.",
    priceAmount: 18000,
    imageUrl: "",
    isAvailable: true,
    isActive: true,
    groups: [],
  },
  {
    id: "p-latte",
    categoryId: "kopi",
    name: "Caffe Latte",
    description: "Espresso dengan susu steamed dan lapisan foam lembut.",
    priceAmount: 25000,
    imageUrl: "",
    isAvailable: true,
    isActive: true,
    groups: [
      SIZE_GROUP(),
      TEMP_GROUP(),
      MILK_GROUP(),
      SUGAR_GROUP(),
      EXTRAS_GROUP(),
    ],
  },
  {
    id: "p-cappuccino",
    categoryId: "kopi",
    name: "Cappuccino",
    description: "Espresso, susu, dan foam tebal dengan taburan bubuk kakao.",
    priceAmount: 24000,
    imageUrl: "",
    // Left sold out on purpose so the preview also shows the "Habis" state.
    isAvailable: false,
    isActive: true,
    groups: [SIZE_GROUP(), TEMP_GROUP(), EXTRAS_GROUP()],
  },
  {
    id: "p-matcha",
    categoryId: "non-kopi",
    name: "Matcha Latte",
    description: "Matcha premium dengan susu segar dan pilihan gula.",
    priceAmount: 28000,
    imageUrl: "",
    isAvailable: true,
    isActive: true,
    groups: [
      SIZE_GROUP(),
      TEMP_GROUP(),
      MILK_GROUP(),
      SUGAR_GROUP(),
      EXTRAS_GROUP(),
    ],
  },
  {
    id: "p-chocolate",
    categoryId: "non-kopi",
    name: "Chocolate",
    description: "Cokelat panas pekat dengan whipped cream.",
    priceAmount: 22000,
    imageUrl: "",
    isAvailable: true,
    isActive: true,
    groups: [],
  },
  {
    id: "p-croissant",
    categoryId: "makanan",
    name: "Croissant",
    description: "Butter croissant panggang, renyah di luar lembut di dalam.",
    priceAmount: 15000,
    imageUrl: "",
    isAvailable: true,
    isActive: true,
    groups: [],
  },
  {
    id: "p-brownie",
    categoryId: "makanan",
    name: "Chocolate Brownie",
    description: "Brownie cokelat fudgy dengan taburan kacang panggang.",
    priceAmount: 18000,
    imageUrl: "",
    isAvailable: true,
    isActive: true,
    groups: [],
  },
  {
    id: "p-sandwich",
    categoryId: "makanan",
    name: "Cheese Sandwich",
    description: "Sandwich keju panggang dengan saus mustard.",
    priceAmount: 22000,
    imageUrl: "",
    isAvailable: true,
    isActive: true,
    groups: [],
  },
];

export function categoryName(categoryId: string): string {
  return CATEGORIES.find((category) => category.id === categoryId)?.name ?? "—";
}

/** Total of the active price deltas for a set of selected option ids. */
export function selectionDelta(
  groups: OptionGroup[],
  selectedOptionIds: string[],
): number {
  let total = 0;
  for (const group of groups) {
    for (const option of group.options) {
      if (selectedOptionIds.includes(option.id))
        total += option.priceDeltaAmount;
    }
  }
  return total;
}

/** Preselects the first active option of every required single-select group. */
export function defaultSelection(product: MenuProduct): string[] {
  const selected: string[] = [];
  for (const group of product.groups) {
    if (group.isRequired && group.selectionType === "SINGLE") {
      const first = group.options.find((option) => option.isActive);
      if (first) selected.push(first.id);
    }
  }
  return selected;
}

/** Maps selected option ids to display labels for the cart. */
export function selectedOptionDetails(
  groups: OptionGroup[],
  selectedOptionIds: string[],
): CartOption[] {
  const details: CartOption[] = [];
  for (const group of groups) {
    for (const option of group.options) {
      if (selectedOptionIds.includes(option.id)) {
        details.push({
          groupName: group.name,
          optionName: option.name,
          priceDeltaAmount: option.priceDeltaAmount,
        });
      }
    }
  }
  return details;
}

export function lineUnitPrice(line: CartLine): number {
  return (
    line.basePriceAmount +
    line.options.reduce((sum, option) => sum + option.priceDeltaAmount, 0)
  );
}

export function lineTotal(line: CartLine): number {
  return lineUnitPrice(line) * line.quantity;
}

export function cartTotal(lines: CartLine[]): number {
  return lines.reduce((sum, line) => sum + lineTotal(line), 0);
}

export function cartCount(lines: CartLine[]): number {
  return lines.reduce((sum, line) => sum + line.quantity, 0);
}

/**
 * Complementary category pairs used by the cart recommendations. Deliberately
 * a flat lookup rather than a real engine — the preview only needs a plausible
 * "Mungkin Kamu Juga Suka" list.
 */
const COMPLEMENTS: Record<string, string[]> = {
  kopi: ["makanan", "non-kopi"],
  "non-kopi": ["makanan", "kopi"],
  makanan: ["kopi", "non-kopi"],
};

/**
 * Suggests products that complement what is already in the cart: the categories
 * paired with the cart's categories, minus anything already added, sold out, or
 * inactive. An empty cart therefore yields no suggestions.
 */
export function recommendProducts(
  products: MenuProduct[],
  lines: CartLine[],
): MenuProduct[] {
  const inCart = new Set(lines.map((line) => line.productId));
  const wanted = new Set<string>();

  for (const line of lines) {
    const product = products.find((item) => item.id === line.productId);
    if (!product) continue;
    for (const categoryId of COMPLEMENTS[product.categoryId] ?? []) {
      wanted.add(categoryId);
    }
  }

  return products.filter(
    (product) =>
      product.isAvailable &&
      product.isActive &&
      !inCart.has(product.id) &&
      wanted.has(product.categoryId),
  );
}

export const SAMPLE_CART: CartLine[] = [
  {
    id: "l-americano",
    productId: "p-americano",
    name: "Iced Americano",
    imageUrl: "",
    quantity: 2,
    basePriceAmount: 18000,
    options: [],
    note: "Jangan terlalu banyak es.",
  },
  {
    id: "l-latte",
    productId: "p-latte",
    name: "Caffe Latte",
    imageUrl: "",
    quantity: 1,
    basePriceAmount: 25000,
    options: [
      { groupName: "Ukuran", optionName: "Large", priceDeltaAmount: 5000 },
      { groupName: "Suhu", optionName: "Iced", priceDeltaAmount: 0 },
      { groupName: "Susu", optionName: "Oat Milk", priceDeltaAmount: 7000 },
      {
        groupName: "Level Gula",
        optionName: "Less Sugar",
        priceDeltaAmount: 0,
      },
      {
        groupName: "Tambahan",
        optionName: "Extra Shot",
        priceDeltaAmount: 8000,
      },
    ],
    note: "Tolong buat lebih strong.",
  },
];
