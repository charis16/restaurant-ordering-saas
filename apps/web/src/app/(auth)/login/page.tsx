import type { Metadata } from "next";

import { LoginForm } from "@/components/auth/login-form";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";

export const metadata: Metadata = {
  title: "Masuk · Restaurant Ordering",
  description: "Masuk ke dashboard merchant.",
};

export default function LoginPage() {
  return (
    <Card className="w-full shadow-sm ring-0 [--card-spacing:--spacing(6)]">
      <CardHeader>
        <CardTitle className="text-headline-lg">Masuk ke dashboard</CardTitle>
        <CardDescription className="text-body-md">
          Gunakan akun merchant Anda untuk melanjutkan.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <LoginForm />
      </CardContent>
    </Card>
  );
}
