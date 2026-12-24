namespace Tarvis.App;

internal static class AccountTariffPresentation
{
    internal static bool IsCurrentSession(string? expectedToken, string? currentToken) =>
        !string.IsNullOrWhiteSpace(expectedToken) &&
        string.Equals(expectedToken, currentToken, StringComparison.Ordinal);

    internal static bool IsCurrentSessionGeneration(long expectedGeneration, long currentGeneration) =>
        expectedGeneration == currentGeneration;

    internal static string SubscriptionStatus(string? status) => status switch
    {
        "active" => "Активна",
        "trial" => "Пробный период",
        "past_due" => "Ожидает оплаты",
        "cancelled" or "canceled" => "Отменена",
        "expired" => "Истекла",
        "pending" => "Ожидает активации",
        _ => "Статус уточняется"
    };

    internal static string PurchaseStatus(string? status) => status switch
    {
        "pending_activation" => "Ожидает активации",
        "activated" => "Активирован",
        "cancelled" or "canceled" => "Отменена · возврат выполнен",
        _ => "Статус уточняется"
    };

    internal static bool CanChangeAutoRenew(string? status) =>
        status is "active" or "trial" or "past_due";

    internal static string Overview(int subscriptionCount, int pendingActivationCount)
    {
        int subscriptions = Math.Max(0, subscriptionCount);
        int pending = Math.Max(0, pendingActivationCount);
        return $"Подписок в аккаунте: {subscriptions} · Ожидают активации: {pending}";
    }

    internal static string BillingKind(string? kind) => kind switch
    {
        "payment" or "top_up" => "Пополнение баланса",
        "subscription_charge" => "Оплата подписки",
        "extra_device_charge" => "Дополнительное устройство",
        "refund" => "Возврат средств",
        "traffic_charge" => "Оплата трафика",
        "adjustment" => "Корректировка баланса",
        _ => "Операция баланса"
    };

    internal static string BillingStatus(string? status) => status switch
    {
        "completed" or "confirmed" => "Выполнено",
        "pending" => "Ожидает оплаты",
        "manual_review" => "Проверяется",
        "failed" => "Не выполнено",
        "cancelled" => "Отменено",
        "refunded" => "Возвращено",
        _ => "Статус уточняется"
    };

    internal static string BillingInterval(string? interval) => interval switch
    {
        "day" => "день",
        "week" => "неделю",
        "month" => "месяц",
        "quarter" => "3 месяца",
        "year" => "год",
        "lifetime" => "весь срок",
        _ => "период"
    };
}
