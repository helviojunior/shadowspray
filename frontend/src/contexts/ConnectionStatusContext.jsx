import { createContext, useContext, useState, useCallback, useRef, useEffect } from "react";

// Tracks backend reachability so the app can show a dismissible "server not
// responding" banner. The message is stored as an i18n KEY (translated where it
// is rendered) so the banner respects the active language.
const ConnectionStatusContext = createContext(null);

export function ConnectionStatusProvider({ children }) {
  const [isConnected, setIsConnected] = useState(true);
  const [errorKey, setErrorKey] = useState(null);
  const [errorCount, setErrorCount] = useState(0);
  const lastErrorTime = useRef(null);

  const markDisconnected = useCallback((key = "connection.failed") => {
    const now = Date.now();
    // Debounce: ignore repeat errors fired within 1s of the last one.
    if (lastErrorTime.current && now - lastErrorTime.current < 1000) return;
    lastErrorTime.current = now;
    setErrorCount((n) => n + 1);
    setIsConnected(false);
    setErrorKey(key);
  }, []);

  const markConnected = useCallback(() => {
    setIsConnected(true);
    setErrorKey(null);
  }, []);

  const resetConnection = useCallback(() => {
    setErrorCount(0);
    setIsConnected(true);
    setErrorKey(null);
    lastErrorTime.current = null;
  }, []);

  // Auto-recover: if no fresh error arrives for 30s, clear the banner.
  useEffect(() => {
    if (isConnected) return undefined;
    const timeout = setTimeout(() => {
      const now = Date.now();
      if (lastErrorTime.current && now - lastErrorTime.current > 30000) markConnected();
    }, 30000);
    return () => clearTimeout(timeout);
  }, [isConnected, errorCount, markConnected]);

  const value = { isConnected, errorKey, errorCount, markDisconnected, markConnected, resetConnection };
  return <ConnectionStatusContext.Provider value={value}>{children}</ConnectionStatusContext.Provider>;
}

export function useConnectionStatus() {
  const ctx = useContext(ConnectionStatusContext);
  if (!ctx) throw new Error("useConnectionStatus must be used within ConnectionStatusProvider");
  return ctx;
}

export default ConnectionStatusContext;
