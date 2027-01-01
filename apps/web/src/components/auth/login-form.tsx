"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { CircleAlert, Eye, EyeOff, LoaderCircle, LogIn } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Tooltip } from "@/components/ui/tooltip";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";

export function LoginForm() {
  const { login, status, user } = useSession();
  const router = useRouter();
  const toast = useToast();

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  // Guards against a double submit while the first attempt is still in flight.
  // `pending` alone cannot do this: it is reset once the attempt settles, and
  // Next.js keeps this route mounted between navigations (cacheComponents), so a
  // stuck `true` here would disable the form forever after a logout.
  const submittingRef = useRef(false);

  // A valid refresh cookie already restored a session; skip the form. A
  // Platform Admin lands on the platform dashboard, a merchant on its own.
  useEffect(() => {
    if (status === "authenticated") {
      router.replace(user?.isPlatformAdmin ? "/platform" : "/dashboard");
    }
  }, [status, user, router]);

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submittingRef.current) return;

    const trimmedEmail = email.trim();
    if (!trimmedEmail || !password) {
      setError("Email dan password wajib diisi.");
      return;
    }

    submittingRef.current = true;
    setError(null);
    setPending(true);

    try {
      const profile = await login(trimmedEmail, password);
      // Drop the secret: this route stays mounted, so it would otherwise still
      // hold the password the next time the form is shown (after a logout).
      setPassword("");
      router.replace(profile.isPlatformAdmin ? "/platform" : "/dashboard");
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Tidak dapat masuk saat ini. Coba lagi.",
      );
    } finally {
      // Always settle, so the retained route never stays stuck on "Memeriksa…".
      submittingRef.current = false;
      setPending(false);
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      className="flex flex-col gap-gutter-md"
      noValidate
    >
      {error ? (
        <Alert variant="destructive">
          <CircleAlert aria-hidden />
          <AlertTitle>Tidak dapat masuk</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-col gap-gutter-sm">
        <Label htmlFor="email">Email</Label>
        <Input
          id="email"
          name="email"
          type="email"
          autoComplete="email"
          required
          disabled={pending}
          placeholder="nama@restoran.com"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          aria-invalid={error ? true : undefined}
          className="min-h-11"
        />
      </div>

      <div className="flex flex-col gap-gutter-sm">
        <Label htmlFor="password">Password</Label>
        <div className="relative">
          <Input
            id="password"
            name="password"
            type={showPassword ? "text" : "password"}
            autoComplete="current-password"
            required
            disabled={pending}
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            aria-invalid={error ? true : undefined}
            className="min-h-11 pr-11"
          />
          <Tooltip
            label={showPassword ? "Sembunyikan password" : "Tampilkan password"}
          >
            <Button
              type="button"
              variant="ghost"
              size="icon"
              disabled={pending}
              onClick={() => setShowPassword((visible) => !visible)}
              aria-label={
                showPassword ? "Sembunyikan password" : "Tampilkan password"
              }
              aria-pressed={showPassword}
              className="absolute top-1/2 right-gutter-xs size-9 -translate-y-1/2 rounded-full text-muted-foreground"
            >
              {showPassword ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
            </Button>
          </Tooltip>
        </div>
      </div>

      <Button
        type="submit"
        className="mt-gutter-xs min-h-11 w-full rounded-full px-gutter-lg text-label-lg"
        disabled={pending}
      >
        {pending ? (
          <LoaderCircle className="animate-spin" aria-hidden />
        ) : (
          <LogIn aria-hidden />
        )}
        {pending ? "Memeriksa…" : "Masuk"}
      </Button>
    </form>
  );
}
