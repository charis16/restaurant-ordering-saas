"use client";

import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  SegmentedControl,
  Stepper,
  Switch,
} from "@/components/design/phase-3b/primitives";
import {
  newId,
  type MenuOption,
  type OptionGroup,
  type SelectionType,
} from "@/components/design/phase-3b/mock-data";
import { formatCurrency } from "@/lib/format";

function emptyOption(): MenuOption {
  return { id: newId("o"), name: "", priceDeltaAmount: 0, isActive: true };
}

function emptyGroup(kind: OptionGroup["kind"]): OptionGroup {
  return {
    id: newId("g"),
    kind,
    name: "",
    selectionType: "SINGLE",
    isRequired: true,
    minSelect: 1,
    maxSelect: 1,
    options: [emptyOption()],
  };
}

/**
 * Keeps min/max consistent with the selection type, so an invalid rule can
 * never be stored: single-select is always exactly one, and a required group
 * always needs at least one pick.
 */
function normalise(group: OptionGroup): OptionGroup {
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

type Props = {
  productName: string;
  basePriceAmount: number;
  initialGroups: OptionGroup[];
  onSave: (groups: OptionGroup[]) => void;
  /** Omitted when the editor is embedded as an always-visible canvas panel. */
  onCancel?: () => void;
};

/** Variant + modifier editor. Shared by the dashboard dialog and the canvas. */
export function OptionsEditor({
  productName,
  basePriceAmount,
  initialGroups,
  onSave,
  onCancel,
}: Props) {
  const [groups, setGroups] = useState<OptionGroup[]>(() =>
    structuredClone(initialGroups),
  );

  const variants = groups.filter((group) => group.kind === "VARIANT");
  const modifiers = groups.filter((group) => group.kind === "MODIFIER");

  function updateGroup(groupId: string, patch: Partial<OptionGroup>) {
    setGroups((current) =>
      current.map((group) =>
        group.id === groupId ? normalise({ ...group, ...patch }) : group,
      ),
    );
  }

  function updateOption(
    groupId: string,
    optionId: string,
    patch: Partial<MenuOption>,
  ) {
    setGroups((current) =>
      current.map((group) =>
        group.id !== groupId
          ? group
          : {
              ...group,
              options: group.options.map((option) =>
                option.id === optionId ? { ...option, ...patch } : option,
              ),
            },
      ),
    );
  }

  function addOption(groupId: string) {
    setGroups((current) =>
      current.map((group) =>
        group.id === groupId
          ? normalise({ ...group, options: [...group.options, emptyOption()] })
          : group,
      ),
    );
  }

  function removeOption(groupId: string, optionId: string) {
    setGroups((current) =>
      current.map((group) =>
        group.id === groupId
          ? normalise({
              ...group,
              options: group.options.filter((option) => option.id !== optionId),
            })
          : group,
      ),
    );
  }

  function removeGroup(groupId: string) {
    setGroups((current) => current.filter((group) => group.id !== groupId));
  }

  function addGroup(kind: OptionGroup["kind"]) {
    setGroups((current) => [...current, emptyGroup(kind)]);
  }

  const invalid = groups.some(
    (group) =>
      group.name.trim() === "" ||
      group.options.length === 0 ||
      group.options.some((option) => option.name.trim() === ""),
  );

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-col gap-1 border-b px-5 py-4">
        <h2 className="font-heading text-base font-medium">
          Varian &amp; tambahan
        </h2>
        <p className="text-sm text-muted-foreground">
          {productName} · harga dasar {formatCurrency(basePriceAmount)}
        </p>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-6 overflow-y-auto px-5 py-5">
        {groups.length === 0 ? (
          <p className="rounded-lg border border-dashed p-3 text-xs text-muted-foreground">
            Item ini belum punya opsi. Pelanggan akan menambahkan langsung ke
            keranjang tanpa konfigurasi.
          </p>
        ) : null}

        <Section
          title="Varian"
          hint="Pilihan yang mengubah harga, misalnya ukuran atau suhu."
          emptyLabel="Belum ada varian."
          addLabel="Tambah varian"
          groups={variants}
          onAdd={() => addGroup("VARIANT")}
          onRemoveGroup={removeGroup}
          onUpdateGroup={updateGroup}
          onAddOption={addOption}
          onUpdateOption={updateOption}
          onRemoveOption={removeOption}
        />

        <Section
          title="Tambahan"
          hint="Add-on opsional seperti susu, level gula, atau extra shot."
          emptyLabel="Belum ada tambahan."
          addLabel="Tambah grup"
          groups={modifiers}
          onAdd={() => addGroup("MODIFIER")}
          onRemoveGroup={removeGroup}
          onUpdateGroup={updateGroup}
          onAddOption={addOption}
          onUpdateOption={updateOption}
          onRemoveOption={removeOption}
        />

        <p className="text-xs text-muted-foreground">
          Harga opsi ditambahkan ke harga dasar item. Grup bertanda wajib harus
          dipilih pelanggan sebelum menambah ke keranjang.
        </p>
      </div>

      <div className="flex items-center gap-2 border-t px-5 py-4">
        <Button type="button" disabled={invalid} onClick={() => onSave(groups)}>
          Simpan pengaturan
        </Button>
        {onCancel ? (
          <Button type="button" variant="ghost" onClick={onCancel}>
            Batal
          </Button>
        ) : null}
        {invalid ? (
          <span className="ml-auto text-xs text-muted-foreground">
            Lengkapi nama grup dan opsi sebelum menyimpan.
          </span>
        ) : null}
      </div>
    </div>
  );
}

type SectionProps = {
  title: string;
  hint: string;
  emptyLabel: string;
  addLabel: string;
  groups: OptionGroup[];
  onAdd: () => void;
  onRemoveGroup: (groupId: string) => void;
  onUpdateGroup: (groupId: string, patch: Partial<OptionGroup>) => void;
  onAddOption: (groupId: string) => void;
  onUpdateOption: (
    groupId: string,
    optionId: string,
    patch: Partial<MenuOption>,
  ) => void;
  onRemoveOption: (groupId: string, optionId: string) => void;
};

function Section({
  title,
  hint,
  emptyLabel,
  addLabel,
  groups,
  onAdd,
  ...groupHandlers
}: SectionProps) {
  return (
    <section className="flex flex-col gap-3">
      <div className="flex items-end justify-between gap-3">
        <div className="flex flex-col gap-0.5">
          <h3 className="font-heading text-sm font-medium">{title}</h3>
          <p className="text-xs text-muted-foreground">{hint}</p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="shrink-0"
          onClick={onAdd}
        >
          <Plus aria-hidden />
          {addLabel}
        </Button>
      </div>

      {groups.length === 0 ? (
        <p className="rounded-lg border border-dashed p-3 text-xs text-muted-foreground">
          {emptyLabel}
        </p>
      ) : (
        <div className="flex flex-col gap-3">
          {groups.map((group) => (
            <GroupCard key={group.id} group={group} {...groupHandlers} />
          ))}
        </div>
      )}
    </section>
  );
}

type GroupCardProps = Omit<
  SectionProps,
  "onAdd" | "title" | "hint" | "emptyLabel" | "addLabel" | "groups"
> & {
  group: OptionGroup;
};

function GroupCard({
  group,
  onRemoveGroup,
  onUpdateGroup,
  onAddOption,
  onUpdateOption,
  onRemoveOption,
}: GroupCardProps) {
  const multiple = group.selectionType === "MULTIPLE";

  return (
    <div className="flex flex-col gap-3 rounded-xl border bg-card p-3">
      <div className="flex items-start gap-2">
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <Input
            value={group.name}
            placeholder="Nama grup, mis. Ukuran"
            aria-label="Nama grup"
            onChange={(event) =>
              onUpdateGroup(group.id, { name: event.target.value })
            }
          />

          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <SegmentedControl<SelectionType>
              size="sm"
              value={group.selectionType}
              options={[
                { value: "SINGLE", label: "Pilih satu" },
                { value: "MULTIPLE", label: "Pilih beberapa" },
              ]}
              onChange={(value) =>
                onUpdateGroup(group.id, { selectionType: value })
              }
            />

            <label className="flex items-center gap-2 text-xs text-muted-foreground">
              <Switch
                checked={group.isRequired}
                label={`Wajib dipilih: ${group.name || "grup"}`}
                onChange={(checked) =>
                  onUpdateGroup(group.id, { isRequired: checked })
                }
              />
              Wajib dipilih
            </label>

            {multiple ? (
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <span>Min</span>
                <Stepper
                  min={0}
                  max={group.maxSelect}
                  value={group.minSelect}
                  label={`min ${group.name || "grup"}`}
                  onChange={(value) =>
                    onUpdateGroup(group.id, { minSelect: value })
                  }
                />
                <span>Maks</span>
                <Stepper
                  min={Math.max(1, group.minSelect)}
                  max={Math.max(group.options.length, 1)}
                  value={group.maxSelect}
                  label={`maks ${group.name || "grup"}`}
                  onChange={(value) =>
                    onUpdateGroup(group.id, { maxSelect: value })
                  }
                />
              </div>
            ) : (
              <span className="text-xs text-muted-foreground">
                Tepat satu pilihan
              </span>
            )}
          </div>
        </div>

        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          className="shrink-0"
          aria-label={`Hapus grup ${group.name || "tanpa nama"}`}
          onClick={() => onRemoveGroup(group.id)}
        >
          <Trash2 aria-hidden />
        </Button>
      </div>

      <div className="flex flex-col gap-2 border-t pt-3">
        <div className="flex items-center gap-2 px-0.5 text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
          <span className="min-w-0 flex-1">Opsi</span>
          <span className="w-28 shrink-0 text-right">Tambahan</span>
          <span className="w-9 shrink-0 text-center">Aktif</span>
          <span className="size-7 shrink-0" />
        </div>

        {group.options.map((option) => (
          <div key={option.id} className="flex items-center gap-2">
            <Input
              value={option.name}
              placeholder="Nama opsi"
              aria-label="Nama opsi"
              className="min-w-0 flex-1"
              onChange={(event) =>
                onUpdateOption(group.id, option.id, {
                  name: event.target.value,
                })
              }
            />

            <div className="relative w-28 shrink-0">
              <span className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-xs text-muted-foreground">
                +Rp
              </span>
              <Input
                type="number"
                min={0}
                step={500}
                inputMode="numeric"
                aria-label="Tambahan harga"
                className="pl-9 text-right"
                value={option.priceDeltaAmount}
                onChange={(event) =>
                  onUpdateOption(group.id, option.id, {
                    priceDeltaAmount: Math.max(
                      0,
                      Number.parseInt(event.target.value, 10) || 0,
                    ),
                  })
                }
              />
            </div>

            <div className="flex w-9 shrink-0 justify-center">
              <Switch
                checked={option.isActive}
                label={`Aktif: ${option.name || "opsi"}`}
                onChange={(checked) =>
                  onUpdateOption(group.id, option.id, { isActive: checked })
                }
              />
            </div>

            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              className="shrink-0"
              aria-label={`Hapus opsi ${option.name || "tanpa nama"}`}
              onClick={() => onRemoveOption(group.id, option.id)}
            >
              <Trash2 aria-hidden />
            </Button>
          </div>
        ))}

        <div>
          <Button
            type="button"
            size="xs"
            variant="ghost"
            onClick={() => onAddOption(group.id)}
          >
            <Plus aria-hidden />
            Tambah opsi
          </Button>
        </div>
      </div>
    </div>
  );
}
