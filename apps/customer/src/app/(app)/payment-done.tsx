import { router } from "expo-router";
import { useEffect } from "react";

/**
 * The payment page returns to fdcustomer://payment-done. The in-app browser
 * normally catches that link itself; if Android hands it to the app instead,
 * step back to the screen that opened the payment (it re-checks the order).
 */
export default function PaymentDone() {
  useEffect(() => {
    if (router.canGoBack()) router.back();
    else router.replace("/orders");
  }, []);
  return null;
}
