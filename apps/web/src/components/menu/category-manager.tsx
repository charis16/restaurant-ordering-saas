"use client";

import { useMemo, useRef, useState } from "react";
import {
  Check,
  EyeOff,
  LoaderCircle,
  Pencil,
  Save,
  Search,
  SlidersHorizontal,
  X,
} from "lucide-react";

import { Pill } from "@/components/dashboard/pill";
import { Modal } from "@/components/platform/modal";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Tooltip } from "@/components/ui/tooltip";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  createCategory,
  deactivateCategory,
  updateCategory,
} from "@/lib/api/merchant";
import type { Category, MenuItem } from "@/lib/api/types";
import { cn } from "@/lib/utils";

type Props = {
  outletId: string;
  categories: Category[];
  /** The outlet's catalog, read only to count how many items a category holds. */
  items: MenuItem[];
  /** `"all"` or a category id — which pill is selected. */
  selectedId: string;
  onSelect: (id: string) => void;
  canManage: boolean;
  /** Held by the page: the header's "Kategori baru" opens this same bar. */
  quickAddOpen: boolean;
  onQuickAddOpenChange: (open: boolean) => void;
  onChanged: () => void;
};

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

const ICON_BUTTON_CLASS =
  "size-8 shrink-0 rounded-full bg-background text-muted-foreground hover:bg-muted";

/**
 * Rail pills (design: category strip). The selected one is tonal; the rest sit
 * flat on the canvas, so an inactive category only has to mute its label.
 */
const RAIL_PILL =
  "inline-flex min-h-9 shrink-0 items-center gap-1.5 rounded-full px-gutter-md text-label-md transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70";

/** Quick-add fields: white inset pills on the strip's grey bar. */
const FIELD_CLASS =
  "h-auto min-h-9 w-full rounded-full border-input/60 bg-card px-gutter-md py-1.5 text-body-sm text-foreground md:text-body-sm";

/**
 * Full-width category strip: the count badge, an inline quick-add bar, and the
 * pill rail that filters the item grid. Renaming and (de)activation moved into
 * the "Kelola Kategori" sheet — the strip itself stays a one-line filter.
 */
export function CategoryManager({
  outletId,
  categories,
  items,
  selectedId,
  onSelect,
  canManage,
  quickAddOpen,
  onQuickAddOpenChange,
  onChanged,
}: Props) {
  const [managing, setManaging] = useState(false);
  const [newName, setNewName] = useState("");
  const [newDescription, setNewDescription] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [sheetQuery, setSheetQuery] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editName, setEditName] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);

  const nameRef = useRef<HTMLInputElement>(null);
  const toast = useToast();

  const countByCategory = useMemo(() => {
    const counts = new Map<string, number>();
    for (const item of items) {
      counts.set(item.categoryId, (counts.get(item.categoryId) ?? 0) + 1);
    }
    return counts;
  }, [items]);

  const filteredCategories = useMemo(() => {
    const needle = sheetQuery.trim().toLowerCase();
    if (!needle) return categories;
    return categories.filter((category) =>
      category.name.toLowerCase().includes(needle),
    );
  }, [categories, sheetQuery]);

  function closeQuickAdd() {
    onQuickAddOpenChange(false);
    setNewName("");
    setNewDescription("");
  }

  async function handleCreate(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = newName.trim();
    if (!name) {
      toast.error("Nama kategori wajib diisi.");
      nameRef.current?.focus();
      return;
    }

    setSubmitting(true);
    try {
      const created = await createCategory(outletId, {
        name,
        description: newDescription.trim(),
      });
      closeQuickAdd();
      toast.success(`Kategori "${created.name}" ditambahkan`);
      onSelect(created.id);
      onChanged();
    } catch (cause) {
      toast.error(messageOf(cause, "Gagal menambah kategori."));
    } finally {
      setSubmitting(false);
    }
  }

  async function handleRename(id: string) {
    const name = editName.trim();
    if (!name) {
      toast.error("Nama kategori wajib diisi.");
      return;
    }

    setBusyId(id);
    try {
      await updateCategory(id, { name });
      setEditingId(null);
      toast.success("Kategori diperbarui");
      onChanged();
    } catch (cause) {
      toast.error(messageOf(cause, "Gagal mengubah kategori."));
    } finally {
      setBusyId(null);
    }
  }

  async function handleDeactivate(category: Category) {
    setBusyId(category.id);
    try {
      await deactivateCategory(category.id);
      toast.success(`${category.name} dinonaktifkan`);
      if (selectedId === category.id) onSelect("all");
      onChanged();
    } catch (cause) {
      toast.error(messageOf(cause, "Gagal menonaktifkan kategori."));
    } finally {
      setBusyId(null);
    }
  }

  return (
    <>
      <section
        aria-label="Kategori Menu"
        className="flex flex-col gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-md shadow-sm lg:p-gutter-lg"
      >
        <div className="flex flex-col justify-between gap-gutter-sm sm:flex-row sm:items-center">
          <div className="flex flex-wrap items-center gap-gutter-sm">
            <h2 className="text-title-md text-foreground">Kategori</h2>
            <span className="rounded-full bg-secondary px-gutter-sm py-0.5 text-label-sm text-primary tabular-nums">
              {categories.length}
            </span>
            <span className="text-body-sm text-muted-foreground">
              Pilih kategori untuk menyaring item menu
            </span>
          </div>

          {canManage ? (
            <button
              type="button"
              onClick={() => setManaging(true)}
              className="inline-flex min-h-8 shrink-0 items-center gap-1 self-start rounded-full border border-border/40 bg-background px-gutter-md text-label-sm text-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 sm:self-auto"
            >
              <SlidersHorizontal
                className="size-4 text-muted-foreground"
                aria-hidden
              />
              Kelola kategori
            </button>
          ) : null}
        </div>

        {canManage && quickAddOpen ? (
          <form
            onSubmit={handleCreate}
            className="flex flex-col gap-gutter-sm rounded-lg border border-primary/30 bg-background p-gutter-md lg:flex-row lg:items-center"
          >
            <div className="grid flex-1 gap-gutter-sm sm:grid-cols-2">
              <Input
                ref={nameRef}
                autoFocus
                value={newName}
                maxLength={120}
                disabled={submitting}
                placeholder="Nama kategori baru (mis. Minuman Dingin)"
                aria-label="Nama kategori baru"
                className={FIELD_CLASS}
                onChange={(event) => setNewName(event.target.value)}
              />
              <Input
                value={newDescription}
                maxLength={500}
                disabled={submitting}
                placeholder="Deskripsi singkat (opsional)"
                aria-label="Deskripsi singkat kategori"
                className={FIELD_CLASS}
                onChange={(event) => setNewDescription(event.target.value)}
              />
            </div>
            <div className="flex shrink-0 items-center gap-gutter-xs self-end lg:ml-auto lg:self-auto">
              <Button
                type="submit"
                disabled={submitting}
                className="min-h-9 rounded-full px-gutter-lg text-label-sm"
              >
                {submitting ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : (
                  <Save aria-hidden />
                )}
                Simpan
              </Button>
              <Button
                type="button"
                variant="ghost"
                disabled={submitting}
                onClick={closeQuickAdd}
                className="min-h-9 rounded-full bg-card px-gutter-md text-label-sm text-foreground shadow-sm hover:bg-muted"
              >
                Batal
              </Button>
            </div>
          </form>
        ) : null}

        <div
          role="group"
          aria-label="Filter kategori"
          className="no-scrollbar flex items-center gap-gutter-xs overflow-x-auto pb-1"
        >
          <button
            type="button"
            aria-pressed={selectedId === "all"}
            onClick={() => onSelect("all")}
            className={cn(
              RAIL_PILL,
              selectedId === "all"
                ? "bg-secondary text-primary"
                : "bg-background text-foreground",
            )}
          >
            Semua
            <span className="tabular-nums">({items.length})</span>
          </button>

          {categories.map((category) => (
            <button
              key={category.id}
              type="button"
              aria-pressed={selectedId === category.id}
              onClick={() => onSelect(category.id)}
              className={cn(
                RAIL_PILL,
                selectedId === category.id
                  ? "bg-secondary text-primary"
                  : category.isActive
                    ? "bg-background text-foreground"
                    : "bg-background text-muted-foreground",
              )}
            >
              {category.name}
              <span className="tabular-nums">
                ({countByCategory.get(category.id) ?? 0})
              </span>
            </button>
          ))}
        </div>
      </section>

      <Modal
        open={managing}
        onClose={() => setManaging(false)}
        title="Kelola Kategori"
        description="Ubah nama atau aktif/nonaktifkan kategori."
        size="lg"
      >
        <div className="relative">
          <Search
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
            aria-hidden
          />
          <Input
            type="search"
            value={sheetQuery}
            placeholder="Cari kategori..."
            aria-label="Cari kategori"
            className="min-h-9 rounded-full border-border/40 bg-card pr-3 pl-9 text-body-sm"
            onChange={(event) => setSheetQuery(event.target.value)}
          />
        </div>

        {filteredCategories.length === 0 ? (
          <p className="py-gutter-lg text-center text-body-sm text-muted-foreground">
            Kategori tidak ditemukan.
          </p>
        ) : (
          <ul className="divide-y divide-border/30 overflow-hidden rounded-lg bg-card px-gutter-md">
            {filteredCategories.map((category) => (
              <li
                key={category.id}
                className="flex items-center justify-between gap-gutter-sm py-gutter-sm"
              >
                {editingId === category.id ? (
                  <form
                    className="flex flex-1 items-center gap-gutter-xs"
                    onSubmit={(event) => {
                      event.preventDefault();
                      void handleRename(category.id);
                    }}
                  >
                    <Input
                      autoFocus
                      value={editName}
                      maxLength={120}
                      disabled={busyId === category.id}
                      aria-label="Nama kategori"
                      className="h-auto min-h-9 flex-1 rounded-md border-border/60 bg-background px-gutter-sm py-1 text-body-sm"
                      onChange={(event) => setEditName(event.target.value)}
                    />
                    <Tooltip label="Simpan nama">
                      <Button
                        type="submit"
                        size="icon-sm"
                        disabled={busyId === category.id}
                        aria-label="Simpan nama"
                        className="size-8 shrink-0 rounded-full bg-secondary text-primary hover:bg-secondary/80"
                      >
                        {busyId === category.id ? (
                          <LoaderCircle className="animate-spin" aria-hidden />
                        ) : (
                          <Check aria-hidden />
                        )}
                      </Button>
                    </Tooltip>
                    <Tooltip label="Batal">
                      <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        disabled={busyId === category.id}
                        aria-label="Batal"
                        onClick={() => setEditingId(null)}
                        className={ICON_BUTTON_CLASS}
                      >
                        <X aria-hidden />
                      </Button>
                    </Tooltip>
                  </form>
                ) : (
                  <>
                    <div className="flex min-w-0 flex-col">
                      <div className="flex items-center gap-gutter-xs">
                        <span
                          className={cn(
                            "truncate text-title-md",
                            category.isActive
                              ? "text-foreground"
                              : "text-muted-foreground",
                          )}
                        >
                          {category.name}
                        </span>
                        {category.isActive ? null : (
                          <Pill tone="neutral">Nonaktif</Pill>
                        )}
                      </div>
                      <span className="text-body-sm text-muted-foreground tabular-nums">
                        {countByCategory.get(category.id) ?? 0} item
                      </span>
                    </div>

                    {canManage ? (
                      <div className="flex shrink-0 items-center gap-gutter-xs">
                        <Tooltip label={`Ubah ${category.name}`}>
                          <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            aria-label={`Ubah ${category.name}`}
                            className={ICON_BUTTON_CLASS}
                            onClick={() => {
                              setEditingId(category.id);
                              setEditName(category.name);
                            }}
                          >
                            <Pencil aria-hidden />
                          </Button>
                        </Tooltip>
                        {category.isActive ? (
                          <Tooltip label={`Nonaktifkan ${category.name}`}>
                            <Button
                              type="button"
                              size="icon-sm"
                              variant="ghost"
                              disabled={busyId === category.id}
                              aria-label={`Nonaktifkan ${category.name}`}
                              className={ICON_BUTTON_CLASS}
                              onClick={() => void handleDeactivate(category)}
                            >
                              {busyId === category.id ? (
                                <LoaderCircle
                                  className="animate-spin"
                                  aria-hidden
                                />
                              ) : (
                                <EyeOff aria-hidden />
                              )}
                            </Button>
                          </Tooltip>
                        ) : null}
                      </div>
                    ) : null}
                  </>
                )}
              </li>
            ))}
          </ul>
        )}
      </Modal>
    </>
  );
}
