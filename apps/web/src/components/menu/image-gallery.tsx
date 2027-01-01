"use client";

import { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, X } from "lucide-react";

type Props = {
  /** Images of a single menu item, in display order. */
  images: string[];
  startIndex?: number;
  onClose: () => void;
};

/**
 * Full-screen image gallery for one menu item. It is opened only when the
 * customer taps an item's image, and it renders that item's images alone — never
 * another item's. Supports left/right controls, horizontal swipe, the image
 * position (e.g. "1 / 4"), Escape and a scrim click to close. It sits above the
 * menu, so nothing behind it (such as add-to-cart) can be triggered.
 */
export function ImageGallery({ images, startIndex = 0, onClose }: Props) {
  const [index, setIndex] = useState(startIndex);
  const touchStartX = useRef<number | null>(null);
  const count = images.length;

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") {
        onClose();
      } else if (event.key === "ArrowRight") {
        setIndex((current) => (current + 1) % count);
      } else if (event.key === "ArrowLeft") {
        setIndex((current) => (current - 1 + count) % count);
      }
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [count, onClose]);

  function go(delta: number) {
    setIndex((current) => (current + delta + count) % count);
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`Galeri gambar, ${index + 1} dari ${count}`}
      className="fixed inset-0 z-50 flex flex-col bg-foreground/90 backdrop-blur-sm"
      onClick={onClose}
      onTouchStart={(event) => {
        touchStartX.current = event.touches[0].clientX;
      }}
      onTouchEnd={(event) => {
        if (touchStartX.current === null) return;
        const delta = event.changedTouches[0].clientX - touchStartX.current;
        touchStartX.current = null;
        if (Math.abs(delta) > 40) go(delta < 0 ? 1 : -1);
      }}
    >
      <div className="flex items-center justify-between gap-gutter-md p-gutter-md text-card">
        <span className="text-label-md tabular-nums">
          {index + 1} / {count}
        </span>
        <button
          type="button"
          aria-label="Tutup galeri"
          onClick={onClose}
          className="inline-flex size-9 items-center justify-center rounded-full bg-card/20 text-card transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
        >
          <X className="size-5" aria-hidden />
        </button>
      </div>

      <div
        className="relative flex min-h-0 flex-1 items-center justify-center px-gutter-md pb-gutter-lg"
        onClick={(event) => event.stopPropagation()}
      >
        {/* The storage host is unknown at build time, so a plain <img> is used
            instead of next/image with remote patterns. */}
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img
          src={images[index]}
          alt=""
          className="max-h-full max-w-full rounded-md object-contain"
        />

        {count > 1 ? (
          <>
            <button
              type="button"
              aria-label="Gambar sebelumnya"
              onClick={() => go(-1)}
              className="absolute left-gutter-md inline-flex size-10 items-center justify-center rounded-full bg-card/20 text-card transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <ChevronLeft className="size-6" aria-hidden />
            </button>
            <button
              type="button"
              aria-label="Gambar berikutnya"
              onClick={() => go(1)}
              className="absolute right-gutter-md inline-flex size-10 items-center justify-center rounded-full bg-card/20 text-card transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <ChevronRight className="size-6" aria-hidden />
            </button>
          </>
        ) : null}
      </div>

      {count > 1 ? (
        <div
          className="flex flex-wrap justify-center gap-gutter-sm px-gutter-md pb-gutter-lg"
          onClick={(event) => event.stopPropagation()}
        >
          {images.map((url, dotIndex) => (
            <button
              key={`${url}-${dotIndex}`}
              type="button"
              aria-label={`Lihat gambar ${dotIndex + 1}`}
              aria-current={dotIndex === index}
              onClick={() => setIndex(dotIndex)}
              className={`size-2.5 rounded-full transition-colors ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 ${
                dotIndex === index ? "bg-card" : "bg-card/40"
              }`}
            />
          ))}
        </div>
      ) : null}
    </div>
  );
}
