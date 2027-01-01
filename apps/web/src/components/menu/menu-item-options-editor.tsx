"use client";

import { useEffect, useRef, useState } from "react";
import { LoaderCircle, Plus, Save, Trash2 } from "lucide-react";

import { Modal } from "@/components/platform/modal";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { ApiError } from "@/lib/api/client";
import {
  fetchMenuItemOptions,
  replaceMenuItemOptions,
} from "@/lib/api/merchant";
import type {
  MenuItemOptions,
  MenuItemOptionsInput,
  OptionSelectionType,
} from "@/lib/api/types";
import { formatAmountInput, parseAmountInput } from "@/lib/format";

/**
 * Variant & modifier editor for one menu item (Phase 3B, ADR-020). Variants
 * price the item, modifiers extend it; every option carries a non-negative IDR
 * delta added to the item's base price. The whole option set is saved at once:
 * groups left out are removed, matching the API's replace semantics.
 */

type OptionKind = "VARIANT" | "MODIFIER";

type EditorOption = {
  key: string;
  name: string;
  priceDeltaAmount: number;
  isActive: boolean;
};

type EditorGroup = {
  key: string;
  kind: OptionKind;
  name: string;
  selectionType: OptionSelectionType;
  isRequired: boolean;
  minSelect: number;
  maxSelect: number;
  options: EditorOption[];
};

function emptyOption(key: string): EditorOption {
  return { key, name: "", priceDeltaAmount: 0, isActive: true };
}

function emptyGroup(
  key: string,
  kind: OptionKind,
  optionKey: string,
): EditorGroup {
  return {
    key,
    kind,
    name: "",
    selectionType: "SINGLE",
    isRequired: true,
    minSelect: 1,
    maxSelect: 1,
    options: [emptyOption(optionKey)],
  };
}

/**
 * Keeps min/max consistent with the selection type, so an invalid rule can
 * never be stored: single-select is always exactly one (or zero when optional),
 * and a required group always needs at least one pick.
 */
function normalise(group: EditorGroup): EditorGroup {
  const optionCount = Math.max(group.options.length, 1);

  if (group.selectionType === "SINGLE") {
    return { ...group, minSelect: group.isRequired ? 1 : 0, maxSelect: 1 };
  }

  const minSelect = group.isRequired ? Math.max(1, group.minSelect) : 0;
  const maxSelect = Math.min(
    Math.max(minSelect, group.maxSelect, 1),
    optionCount,
  );
  return { ...group, minSelect, maxSelect };
}

/** Flattens the API shape into one editable list, variants first. */
function toEditorGroups(options: MenuItemOptions): EditorGroup[] {
  const map = (
    kind: OptionKind,
    groups: MenuItemOptions["variants"],
  ): EditorGroup[] =>
    groups.map((group) => ({
      key: group.id,
      kind,
      name: group.name,
      selectionType: group.selectionType,
      isRequired: group.isRequired,
      minSelect: group.minSelect,
      maxSelect: group.maxSelect,
      options: group.options.map((option) => ({
        key: option.id,
        name: option.name,
        priceDeltaAmount: option.priceDeltaAmount,
        isActive: option.isActive,
      })),
    }));

  return [
    ...map("VARIANT", options.variants),
    ...map("MODIFIER", options.modifiers),
  ];
}

/** Splits the editable list back into the API's variants/modifiers payload. */
function toInput(groups: EditorGroup[]): MenuItemOptionsInput {
  const map = (kind: OptionKind) =>
    groups
      .filter((group) => group.kind === kind)
      .map((group) => ({
        name: group.name.trim(),
        selectionType: group.selectionType,
        isRequired: group.isRequired,
        minSelect: group.minSelect,
        maxSelect: group.maxSelect,
        options: group.options.map((option) => ({
          name: option.name.trim(),
          priceDeltaAmount: option.priceDeltaAmount,
          isActive: option.isActive,
        })),
      }));

  return { variants: map("VARIANT"), modifiers: map("MODIFIER") };
}

const ICON_BUTTON_CLASS =
  "size-8 shrink-0 rounded-full bg-background text-muted-foreground hover:bg-muted";

type Props = {
  itemId: string;
  /** Subtitle shown under the sheet title, e.g. the item name and base price. */
  description?: string;
  onSaved: () => void;
  onCancel: () => void;
};

export function MenuItemOptionsEditor({
  itemId,
  description,
  onSaved,
  onCancel,
}: Props) {
  const [groups, setGroups] = useState<EditorGroup[] | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  const keyRef = useRef(0);

  function newKey(prefix: string): string {
    keyRef.current += 1;
    return `${prefix}-new-${keyRef.current}`;
  }

  useEffect(() => {
    let cancelled = false;

    void (async () => {
      try {
        const options = await fetchMenuItemOptions(itemId);
        if (!cancelled) setGroups(toEditorGroups(options));
      } catch (cause) {
        if (!cancelled) {
          setLoadError(
            cause instanceof ApiError
              ? cause.message
              : "Opsi tidak dapat dimuat.",
          );
        }
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [itemId]);

  function updateGroup(key: string, patch: Partial<EditorGroup>) {
    setGroups(
      (current) =>
        current?.map((group) =>
          group.key === key ? normalise({ ...group, ...patch }) : group,
        ) ?? current,
    );
  }

  function updateOption(
    groupKey: string,
    optionKey: string,
    patch: Partial<EditorOption>,
  ) {
    setGroups(
      (current) =>
        current?.map((group) =>
          group.key !== groupKey
            ? group
            : {
                ...group,
                options: group.options.map((option) =>
                  option.key === optionKey ? { ...option, ...patch } : option,
                ),
              },
        ) ?? current,
    );
  }

  function addOption(groupKey: string) {
    setGroups(
      (current) =>
        current?.map((group) =>
          group.key === groupKey
            ? normalise({
                ...group,
                options: [...group.options, emptyOption(newKey("option"))],
              })
            : group,
        ) ?? current,
    );
  }

  function removeOption(groupKey: string, optionKey: string) {
    setGroups(
      (current) =>
        current?.map((group) =>
          group.key === groupKey
            ? normalise({
                ...group,
                options: group.options.filter(
                  (option) => option.key !== optionKey,
                ),
              })
            : group,
        ) ?? current,
    );
  }

  function removeGroup(key: string) {
    setGroups(
      (current) => current?.filter((group) => group.key !== key) ?? current,
    );
  }

  function addGroup(kind: OptionKind) {
    setGroups((current) => [
      ...(current ?? []),
      emptyGroup(newKey(kind.toLowerCase()), kind, newKey("option")),
    ]);
  }

  const invalid =
    !groups ||
    groups.some(
      (group) =>
        group.name.trim() === "" ||
        group.options.length === 0 ||
        group.options.some((option) => option.name.trim() === ""),
    );

  async function handleSave() {
    if (!groups || pending || invalid) return;
    setPending(true);
    setSaveError(null);
    try {
      await replaceMenuItemOptions(itemId, toInput(groups));
      setPending(false);
      onSaved();
    } catch (cause) {
      setSaveError(
        cause instanceof ApiError
          ? cause.message
          : "Tidak dapat menyimpan opsi. Coba lagi.",
      );
      setPending(false);
    }
  }

  const variants = (groups ?? []).filter((group) => group.kind === "VARIANT");
  const modifiers = (groups ?? []).filter((group) => group.kind === "MODIFIER");

  return (
    <Modal
      open
      onClose={onCancel}
      title="Varian & tambahan"
      description={description}
      size="lg"
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            disabled={pending}
            onClick={onCancel}
            className="min-h-10 rounded-full bg-card px-gutter-lg text-label-md text-foreground shadow-sm hover:bg-muted"
          >
            Batal
          </Button>
          <Button
            type="button"
            disabled={pending || invalid}
            onClick={() => void handleSave()}
            className="min-h-10 rounded-full px-gutter-lg text-label-md"
          >
            {pending ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : (
              <Save aria-hidden />
            )}
            Simpan pengaturan
          </Button>
        </>
      }
    >
      {loadError ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal memuat opsi</AlertTitle>
          <AlertDescription>{loadError}</AlertDescription>
        </Alert>
      ) : !groups ? (
        <div className="flex flex-col gap-gutter-md">
          <Skeleton className="h-32 w-full rounded-md" />
          <Skeleton className="h-32 w-full rounded-md" />
        </div>
      ) : (
        <>
          {saveError ? (
            <Alert variant="destructive">
              <AlertTitle>Gagal menyimpan</AlertTitle>
              <AlertDescription>{saveError}</AlertDescription>
            </Alert>
          ) : null}

          <Section
            title="Varian"
            hint="Pilihan yang mengubah harga, misalnya ukuran atau level pedas."
            emptyLabel="Belum ada varian."
            addLabel="Tambah varian"
            groups={variants}
            pending={pending}
            onAdd={() => addGroup("VARIANT")}
            onRemoveGroup={removeGroup}
            onUpdateGroup={updateGroup}
            onAddOption={addOption}
            onUpdateOption={updateOption}
            onRemoveOption={removeOption}
          />

          <Section
            title="Tambahan"
            hint="Add-on opsional seperti telur, kerupuk, atau ekstra sambal."
            emptyLabel="Belum ada tambahan."
            addLabel="Tambah grup"
            groups={modifiers}
            pending={pending}
            onAdd={() => addGroup("MODIFIER")}
            onRemoveGroup={removeGroup}
            onUpdateGroup={updateGroup}
            onAddOption={addOption}
            onUpdateOption={updateOption}
            onRemoveOption={removeOption}
          />

          <p className="text-body-sm text-muted-foreground">
            Harga opsi ditambahkan ke harga dasar item. Grup bertanda wajib
            harus dipilih pelanggan sebelum menambah ke keranjang. Grup yang
            dihapus akan hilang saat disimpan.
          </p>

          {invalid ? (
            <p className="text-body-sm text-muted-foreground">
              Lengkapi nama grup dan opsi sebelum menyimpan.
            </p>
          ) : null}
        </>
      )}
    </Modal>
  );
}

type SectionProps = {
  title: string;
  hint: string;
  emptyLabel: string;
  addLabel: string;
  groups: EditorGroup[];
  pending: boolean;
  onAdd: () => void;
  onRemoveGroup: (key: string) => void;
  onUpdateGroup: (key: string, patch: Partial<EditorGroup>) => void;
  onAddOption: (groupKey: string) => void;
  onUpdateOption: (
    groupKey: string,
    optionKey: string,
    patch: Partial<EditorOption>,
  ) => void;
  onRemoveOption: (groupKey: string, optionKey: string) => void;
};

function Section({
  title,
  hint,
  emptyLabel,
  addLabel,
  groups,
  onAdd,
  ...rest
}: SectionProps) {
  return (
    <section className="flex flex-col gap-gutter-md rounded-md bg-card p-gutter-lg">
      <div className="flex flex-col items-start justify-between gap-gutter-sm sm:flex-row sm:items-center">
        <div className="flex flex-col gap-gutter-xs">
          <span className="text-title-md text-foreground">{title}</span>
          <span className="text-body-sm text-pretty text-muted-foreground">
            {hint}
          </span>
        </div>
        <button
          type="button"
          disabled={rest.pending}
          onClick={onAdd}
          className="inline-flex min-h-8 shrink-0 items-center gap-gutter-xs rounded-full bg-background px-gutter-md text-label-sm text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:pointer-events-none disabled:opacity-50"
        >
          <Plus className="size-4" aria-hidden />
          {addLabel}
        </button>
      </div>

      {groups.length === 0 ? (
        <p className="text-body-sm text-muted-foreground">{emptyLabel}</p>
      ) : (
        <div className="flex flex-col gap-gutter-md">
          {groups.map((group) => (
            <GroupCard key={group.key} group={group} {...rest} />
          ))}
        </div>
      )}
    </section>
  );
}

type GroupCardProps = Omit<
  SectionProps,
  "onAdd" | "title" | "hint" | "emptyLabel" | "addLabel" | "groups"
> & { group: EditorGroup };

function GroupCard({
  group,
  pending,
  onRemoveGroup,
  onUpdateGroup,
  onAddOption,
  onUpdateOption,
  onRemoveOption,
}: GroupCardProps) {
  const multiple = group.selectionType === "MULTIPLE";
  const name = group.name.trim() || "grup";

  return (
    <div className="flex flex-col gap-gutter-md rounded-md bg-background p-gutter-md">
      <div className="flex items-start gap-gutter-sm">
        <div className="flex min-w-0 flex-1 flex-col gap-gutter-md">
          <div className="flex flex-col gap-gutter-xs">
            <Label
              htmlFor={`group-name-${group.key}`}
              className="text-label-sm text-muted-foreground"
            >
              Nama grup
            </Label>
            <Input
              id={`group-name-${group.key}`}
              value={group.name}
              placeholder="Mis. Ukuran"
              maxLength={120}
              disabled={pending}
              className="bg-card"
              onChange={(event) =>
                onUpdateGroup(group.key, { name: event.target.value })
              }
            />
          </div>

          <div className="flex flex-wrap items-end gap-x-gutter-md gap-y-gutter-sm">
            <div className="flex flex-col gap-gutter-xs">
              <Label
                htmlFor={`group-selection-${group.key}`}
                className="text-label-sm text-muted-foreground"
              >
                Pilihan
              </Label>
              <Select
                id={`group-selection-${group.key}`}
                value={group.selectionType}
                disabled={pending}
                onChange={(event) =>
                  onUpdateGroup(group.key, {
                    selectionType: event.target.value as OptionSelectionType,
                  })
                }
              >
                <option value="SINGLE">Pilih satu</option>
                <option value="MULTIPLE">Pilih beberapa</option>
              </Select>
            </div>

            {multiple ? (
              <div className="flex items-end gap-gutter-sm">
                <div className="flex flex-col gap-gutter-xs">
                  <Label
                    htmlFor={`group-min-${group.key}`}
                    className="text-label-sm text-muted-foreground"
                  >
                    Min
                  </Label>
                  <Input
                    id={`group-min-${group.key}`}
                    type="number"
                    min={0}
                    max={group.maxSelect}
                    inputMode="numeric"
                    className="w-16 bg-card"
                    value={group.minSelect}
                    disabled={pending}
                    onChange={(event) =>
                      onUpdateGroup(group.key, {
                        minSelect: Math.max(
                          0,
                          Number.parseInt(event.target.value, 10) || 0,
                        ),
                      })
                    }
                  />
                </div>
                <div className="flex flex-col gap-gutter-xs">
                  <Label
                    htmlFor={`group-max-${group.key}`}
                    className="text-label-sm text-muted-foreground"
                  >
                    Maks
                  </Label>
                  <Input
                    id={`group-max-${group.key}`}
                    type="number"
                    min={Math.max(1, group.minSelect)}
                    max={Math.max(group.options.length, 1)}
                    inputMode="numeric"
                    className="w-16 bg-card"
                    value={group.maxSelect}
                    disabled={pending}
                    onChange={(event) =>
                      onUpdateGroup(group.key, {
                        maxSelect: Math.max(
                          1,
                          Number.parseInt(event.target.value, 10) || 1,
                        ),
                      })
                    }
                  />
                </div>
              </div>
            ) : (
              <span className="pb-2 text-body-sm text-muted-foreground">
                Tepat satu pilihan
              </span>
            )}

            <label className="flex items-center gap-gutter-sm pb-2 text-body-sm text-foreground">
              <input
                type="checkbox"
                checked={group.isRequired}
                disabled={pending}
                onChange={(event) =>
                  onUpdateGroup(group.key, { isRequired: event.target.checked })
                }
                className="size-4 rounded border-input accent-primary"
              />
              Wajib dipilih
            </label>
          </div>
        </div>

        <Tooltip label={`Hapus grup ${name}`}>
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            className={ICON_BUTTON_CLASS}
            disabled={pending}
            aria-label={`Hapus grup ${name}`}
            onClick={() => onRemoveGroup(group.key)}
          >
            <Trash2 aria-hidden />
          </Button>
        </Tooltip>
      </div>

      <div className="flex flex-col gap-gutter-sm border-t border-border/40 pt-gutter-md">
        <div className="flex items-center gap-gutter-sm px-0.5 text-label-sm text-muted-foreground uppercase">
          <span className="min-w-0 flex-1">Opsi</span>
          <span className="w-28 shrink-0 text-right">Tambahan</span>
          <span className="w-9 shrink-0 text-center">Aktif</span>
          <span className="size-7 shrink-0" />
        </div>

        {group.options.map((option, index) => (
          <div key={option.key} className="flex items-center gap-gutter-sm">
            <Input
              value={option.name}
              placeholder="Nama opsi"
              aria-label={`Nama opsi ${index + 1} pada ${name}`}
              className="min-w-0 flex-1 bg-card"
              maxLength={120}
              disabled={pending}
              onChange={(event) =>
                onUpdateOption(group.key, option.key, {
                  name: event.target.value,
                })
              }
            />

            <div className="relative w-28 shrink-0">
              <span className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-body-sm text-muted-foreground">
                +Rp
              </span>
              <Input
                type="text"
                inputMode="numeric"
                aria-label="Tambahan harga"
                className="bg-card pl-9 text-right tabular-nums"
                value={formatAmountInput(String(option.priceDeltaAmount))}
                disabled={pending}
                onChange={(event) =>
                  onUpdateOption(group.key, option.key, {
                    priceDeltaAmount: parseAmountInput(event.target.value) ?? 0,
                  })
                }
              />
            </div>

            <div className="flex w-9 shrink-0 justify-center">
              <input
                type="checkbox"
                checked={option.isActive}
                disabled={pending}
                aria-label={`Aktif: ${option.name.trim() || "opsi"}`}
                onChange={(event) =>
                  onUpdateOption(group.key, option.key, {
                    isActive: event.target.checked,
                  })
                }
                className="size-4 rounded border-input accent-primary"
              />
            </div>

            <Tooltip label={`Hapus opsi ${option.name.trim() || "tanpa nama"}`}>
              <Button
                type="button"
                size="icon-sm"
                variant="ghost"
                className={ICON_BUTTON_CLASS}
                disabled={pending}
                aria-label={`Hapus opsi ${option.name.trim() || "tanpa nama"}`}
                onClick={() => onRemoveOption(group.key, option.key)}
              >
                <Trash2 aria-hidden />
              </Button>
            </Tooltip>
          </div>
        ))}

        <div>
          <button
            type="button"
            disabled={pending}
            onClick={() => onAddOption(group.key)}
            className="inline-flex min-h-8 items-center gap-gutter-xs rounded-full bg-card px-gutter-md text-label-sm text-primary shadow-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:pointer-events-none disabled:opacity-50"
          >
            <Plus className="size-4" aria-hidden />
            Tambah opsi
          </button>
        </div>
      </div>
    </div>
  );
}
