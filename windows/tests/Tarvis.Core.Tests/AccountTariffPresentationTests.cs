using Tarvis.App;

namespace Tarvis.Core.Tests;

public sealed class AccountTariffPresentationTests
{
    [Theory]
    [InlineData("active", "Активна")]
    [InlineData("trial", "Пробный период")]
    [InlineData("past_due", "Ожидает оплаты")]
    [InlineData("expired", "Истекла")]
    [InlineData("unknown", "Статус уточняется")]
    public void SubscriptionStatus_IsLocalized(string status, string expected) =>
        Assert.Equal(expected, AccountTariffPresentation.SubscriptionStatus(status));

    [Theory]
    [InlineData("pending_activation", "Ожидает активации")]
    [InlineData("activated", "Активирован")]
    [InlineData("cancelled", "Отменена · возврат выполнен")]
    [InlineData("unknown", "Статус уточняется")]
    public void PurchaseStatus_IsLocalized(string status, string expected) =>
        Assert.Equal(expected, AccountTariffPresentation.PurchaseStatus(status));

    [Theory]
    [InlineData("active", true)]
    [InlineData("trial", true)]
    [InlineData("past_due", true)]
    [InlineData("expired", false)]
    [InlineData("cancelled", false)]
    [InlineData("unknown", false)]
    public void AutoRenewCanOnlyChangeForBillableSubscriptions(string status, bool expected) =>
        Assert.Equal(expected, AccountTariffPresentation.CanChangeAutoRenew(status));

    [Theory]
    [InlineData("month", "месяц")]
    [InlineData("year", "год")]
    [InlineData("lifetime", "весь срок")]
    [InlineData("unknown", "период")]
    public void BillingInterval_IsLocalized(string interval, string expected) =>
        Assert.Equal(expected, AccountTariffPresentation.BillingInterval(interval));

    [Theory]
    [InlineData(0, 0, "Подписок в аккаунте: 0 · Ожидают активации: 0")]
    [InlineData(2, 1, "Подписок в аккаунте: 2 · Ожидают активации: 1")]
    [InlineData(-1, -3, "Подписок в аккаунте: 0 · Ожидают активации: 0")]
    public void Overview_ShowsAllSubscriptionsAndPendingQueue(int subscriptions, int pending, string expected) =>
        Assert.Equal(expected, AccountTariffPresentation.Overview(subscriptions, pending));

}