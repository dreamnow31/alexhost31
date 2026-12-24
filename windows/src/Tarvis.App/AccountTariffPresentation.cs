namespace Tarvis.App;

internal static class AccountTariffPresentation
{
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
