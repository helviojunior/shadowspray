import { useEffect, useRef } from "react";
import { useConnectionStatus } from "contexts/ConnectionStatusContext";

// Polls the backend liveness probe (/healthz, same origin as the SPA) and
// drives the connection banner. It takes 3 consecutive failures (~30s) to flag
// "down" and 2 consecutive successes to clear it, so brief blips don't flap.
export default function ConnectionBridge({ children }) {
  const { markConnected, markDisconnected, isConnected } = useConnectionStatus();
  const failures = useRef(0);
  const successes = useRef(0);

  useEffect(() => {
    const check = async () => {
      try {
        const controller = new AbortController();
        const timer = setTimeout(() => controller.abort(), 8000);
        const res = await fetch("/healthz", { method: "GET", cache: "no-store", signal: controller.signal });
        clearTimeout(timer);
        if (res.ok) {
          failures.current = 0;
          successes.current += 1;
          if (!isConnected && successes.current >= 2) markConnected();
        } else {
          successes.current = 0;
          failures.current += 1;
          if (failures.current >= 3) markDisconnected("connection.apiError");
        }
      } catch {
        successes.current = 0;
        failures.current += 1;
        if (failures.current >= 3) markDisconnected("connection.notResponding");
      }
    };
    const initial = setTimeout(check, 3000);
    const interval = setInterval(check, 10000);
    return () => { clearTimeout(initial); clearInterval(interval); };
  }, [markConnected, markDisconnected, isConnected]);

  return children;
}
