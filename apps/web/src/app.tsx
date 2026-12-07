import { useEffect, useSyncExternalStore } from "react";
import { LoaderCircle } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Brand } from "@/components/brand";
import { ThemeButton } from "@/components/theme-button";
import { session } from "@/auth/session";
import { ChangePassword, Login } from "@/auth/pages";
import type { BusinessRoutes } from "@/workbench/routes";
import { Workbench } from "@/workbench/workbench";

export function App({ businessRoutes }: { businessRoutes?: BusinessRoutes } = {}) {
  const state = useSyncExternalStore(session.subscribe, session.getSnapshot);
  useEffect(() => {
    void session.initialize();
  }, []);
  if (state.status === "loading")
    return (
      <main className="flex min-h-screen items-center justify-center text-sm text-muted-foreground">
        <LoaderCircle className="mr-2 size-4 animate-spin" />
        正在检查登录状态…
      </main>
    );
  if (state.status === "signed-out") return <Login message={state.message} />;
  if (state.status === "unavailable")
    return (
      <main className="flex min-h-screen items-center justify-center px-5">
        <section className="w-full max-w-md rounded-3xl border bg-card p-8">
          <div className="flex items-start justify-between gap-3">
            <Brand />
            <ThemeButton />
          </div>
          <h1 className="mt-8 text-xl font-semibold">暂时无法连接</h1>
          <p className="mt-3 text-sm leading-6 text-muted-foreground">
            {state.message}
          </p>
          <Button className="mt-6" onClick={() => location.reload()}>
            重新尝试
          </Button>
        </section>
      </main>
    );
  if (state.account.must_change_password)
    return <ChangePassword account={state.account} />;
  return <Workbench key={state.account.account_id} account={state.account} businessRoutes={businessRoutes} />;
}
