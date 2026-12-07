import logo from "../assets/keel.svg";

export function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <div className="flex items-center gap-3">
      <img src={logo} alt="" className="size-10 rounded-xl" />
      <div>
        <div className="text-base font-semibold tracking-wide">
          Keel
        </div>
        {!compact && (
          <div className="text-xs text-muted-foreground">
            企业级应用底座
          </div>
        )}
      </div>
    </div>
  );
}
