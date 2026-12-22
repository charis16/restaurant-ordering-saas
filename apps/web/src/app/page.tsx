"use client";

import { useCallback, useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

const API_BASE_URL =
  process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost/api/v1";

type Status = "checking" | "ok" | "down";

type ServiceStatus = {
  api: Status;
  database: Status;
  service: string;
};

type ApiInfo = { service?: string; version?: string };
type Readiness = { checks?: { database?: string } };

const INITIAL_STATUS: ServiceStatus = {
  api: "checking",
  database: "checking",
  service: "",
};

function apiOrigin(baseUrl: string): string {
  try {
    return new URL(baseUrl).origin;
  } catch {
    return "";
  }
}

async function probeServices(): Promise<ServiceStatus> {
  const status: ServiceStatus = { api: "down", database: "down", service: "" };

  try {
    const res = await fetch(API_BASE_URL, { cache: "no-store" });
    const body = (await res.json()) as ApiInfo;
    status.api = res.ok ? "ok" : "down";
    if (body.service) status.service = `${body.service} · ${body.version}`;
  } catch {
    status.api = "down";
  }

  try {
    const res = await fetch(`${apiOrigin(API_BASE_URL)}/readyz`, {
      cache: "no-store",
    });
    const body = (await res.json()) as Readiness;
    status.database = body.checks?.database === "ok" ? "ok" : "down";
  } catch {
    status.database = "down";
  }

  return status;
}

export default function Home() {
  const [status, setStatus] = useState<ServiceStatus>(INITIAL_STATUS);

  const apply = useCallback((next: ServiceStatus) => setStatus(next), []);

  useEffect(() => {
    let active = true;
    void probeServices().then((next) => {
      if (active) apply(next);
    });
    return () => {
      active = false;
    };
  }, [apply]);

  function recheck() {
    setStatus(INITIAL_STATUS);
    void probeServices().then(apply);
  }

  return (
    <main className="flex flex-1 flex-col items-center justify-center gap-8 px-6 py-16">
      <div className="flex max-w-md flex-col items-center gap-3 text-center">
        <span className="rounded-full border px-3 py-1 font-mono text-xs text-muted-foreground">
          Phase 1 · Foundation
        </span>
        <h1 className="text-3xl font-semibold tracking-tight">
          Restaurant Ordering SaaS
        </h1>
        <p className="text-sm text-balance text-muted-foreground">
          Multi-tenant QR ordering platform. Customer ordering and merchant
          authentication arrive in later phases.
        </p>
      </div>

      <section
        aria-label="Service status"
        className="w-full max-w-md rounded-2xl border bg-card p-2 text-card-foreground"
      >
        <StatusRow label="API" status={status.api} detail={status.service} />
        <div className="mx-3 h-px bg-border" />
        <StatusRow
          label="Database"
          status={status.database}
          detail="PostgreSQL · /readyz"
        />
      </section>

      <div className="flex flex-col items-center gap-3">
        <Button variant="outline" size="sm" onClick={recheck}>
          <RefreshCw />
          Re-check
        </Button>
        <p className="font-mono text-xs text-muted-foreground">
          {API_BASE_URL}
        </p>
      </div>
    </main>
  );
}

function StatusRow({
  label,
  status,
  detail,
}: {
  label: string;
  status: Status;
  detail?: string;
}) {
  const copy: Record<Status, string> = {
    checking: "Checking…",
    ok: "Operational",
    down: "Unreachable",
  };

  return (
    <div className="flex items-center justify-between gap-4 rounded-xl px-3 py-3">
      <div className="flex min-w-0 flex-col">
        <span className="text-sm font-medium">{label}</span>
        {detail ? (
          <span className="truncate font-mono text-xs text-muted-foreground">
            {detail}
          </span>
        ) : null}
      </div>
      <span className="flex shrink-0 items-center gap-2 text-sm text-muted-foreground">
        {copy[status]}
        <span
          className={cn(
            "size-2 rounded-full",
            status === "ok" && "bg-emerald-500",
            status === "down" && "bg-red-500",
            status === "checking" && "animate-pulse bg-amber-500",
          )}
        />
      </span>
    </div>
  );
}
