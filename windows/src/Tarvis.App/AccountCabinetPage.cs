using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace Tarvis.App;

internal sealed partial class MainWindow
{
    private readonly AccountSessionStore accountSession = new();
    private readonly SemaphoreSlim accountRefreshGate = new(1, 1);
    private readonly StackPanel accountContent = new() { Spacing = 12 };
    private readonly TextBox accountUsername = new() { Header = "Логин", PlaceholderText = "Логин личного кабинета", MaxWidth = 420 };
    private readonly PasswordBox accountPassword = new() { Header = "Пароль", MaxWidth = 420 };
    private readonly TextBlock accountStatus = new() { TextWrapping = TextWrapping.Wrap };
    private readonly StackPanel accountSubscriptions = new() { Spacing = 8 };
    private readonly StackPanel accountPending = new() { Spacing = 8 };
    private readonly StackPanel accountCatalog = new() { Spacing = 8 };
    private readonly StackPanel accountHistory = new() { Spacing = 6 };
    private readonly StackPanel accountBillingHistory = new() { Spacing = 6 };
    private readonly StackPanel accountSummary = new() { Spacing = 6 };
    private readonly Dictionary<string, string> pendingTariffPurchaseKeys = new(StringComparer.Ordinal);
    private string? accountToken;
    private long accountSessionGeneration;

    private void BuildAccountCabinetPage()
    {
        accountToken = accountSession.ReadAccessToken();
        accountContent.Children.Clear();
        if (string.IsNullOrWhiteSpace(accountToken))
        {
            accountContent.Children.Add(new TextBlock { Text = "Войдите в личный кабинет. Пароль используется только для входа и не сохраняется.", TextWrapping = TextWrapping.Wrap });
            accountContent.Children.Add(accountUsername);
            accountContent.Children.Add(accountPassword);
            accountContent.Children.Add(Button("Войти", AccountLoginAsync, "Войти в AlexHost31 и сохранить защищённую сессию.", "Вход в личный кабинет"));
        }
        else
        {
            accountContent.Children.Add(Button("Обновить данные", RefreshAccountCabinetAsync));
            accountContent.Children.Add(Button("Выйти", AccountLogoutAsync));
            accountContent.Children.Add(accountSummary);
            accountContent.Children.Add(new TextBlock { Text = "Активные тарифы", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountSubscriptions);
            accountContent.Children.Add(new TextBlock { Text = "Ожидают активации · очередь FIFO", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountPending);
            accountContent.Children.Add(new TextBlock { Text = "Каталог тарифов", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountCatalog);
            accountContent.Children.Add(new TextBlock { Text = "История покупок тарифов", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountHistory);
            accountContent.Children.Add(new TextBlock { Text = "История платежей и операций баланса", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountBillingHistory);
            _ = RefreshAccountCabinetAsync();
        }
        accountContent.Children.Add(accountStatus);
        if (accountContent.Parent is null) body.Children.Add(accountContent);
    }

    private AccountApiClient CreateAccountApi() => new();

    private async Task AccountLoginAsync()
    {
        // A later login or logout supersedes this request. Never allow a late
        // response to restore a session after the user has moved on.
        long loginGeneration = ++accountSessionGeneration;
        using var api = CreateAccountApi();
        string token = await api.LoginAsync(accountUsername.Text, accountPassword.Password);
        if (!AccountTariffPresentation.IsCurrentSessionGeneration(loginGeneration, accountSessionGeneration))
        {
            // The server created a session for a request that is now stale.
            // Best-effort revoke it rather than leave an orphaned live token.
            try { await api.LogoutAsync(token); } catch { }
            return;
        }
        accountSession.WriteAccessToken(token);
        accountToken = token;
        accountPassword.Password = "";
        BuildAccountCabinetPage();
        ShowSuccess("Вход выполнен. Сессия защищена средствами Windows.");
    }

    private async Task AccountLogoutAsync()
    {
        long logoutGeneration = ++accountSessionGeneration;
        string? token = accountToken;
        // Invalidate the local session before awaiting the network logout so any
        // in-flight refresh or rendered action becomes stale immediately.
        accountToken = null;
        accountSession.Clear();
        pendingTariffPurchaseKeys.Clear();
        string? logoutWarning = null;
        if (!string.IsNullOrWhiteSpace(token))
        {
            using var api = CreateAccountApi();
            try { await api.LogoutAsync(token); }
            catch (Exception error)
            {
                logoutWarning = "Локальная сессия завершена, но сервер не подтвердил выход: " + error.Message;
            }
        }
        if (!AccountTariffPresentation.IsCurrentSessionGeneration(logoutGeneration, accountSessionGeneration))
            return;
        BuildAccountCabinetPage();
        if (logoutWarning is null) ShowSuccess("Вы вышли из личного кабинета.");
        else accountStatus.Text = logoutWarning;
    }

    private async Task RefreshAccountCabinetAsync()
    {
        string? refreshToken = accountToken;
        if (string.IsNullOrWhiteSpace(refreshToken)) return;
        // Serialize refreshes. A late response from an older session must
        // never repaint the cabinet after logout or a new login.
        await accountRefreshGate.WaitAsync();
        try
        {
            if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
            accountStatus.Text = "Загружаем данные личного кабинета…";
            try
            {
                using var api = CreateAccountApi();
                var summary = await api.GetSummaryAsync(refreshToken);
                if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
                var tariffs = await api.GetTariffsAsync(refreshToken);
                if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
                var catalog = await api.GetCatalogAsync();
                if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
            accountSummary.Children.Clear();
            accountSummary.Children.Add(new TextBlock { Text = $"Баланс: {(summary.BalanceRub is { } balance ? balance.ToString("N2") + " ₽" : "—")}", FontSize = 20, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountSummary.Children.Add(new TextBlock { Text = $"Тариф в сводке: {summary.PlanName ?? "—"} · Устройств: {summary.DeviceCount?.ToString() ?? "—"}" });
            accountSummary.Children.Add(new TextBlock
            {
                Text = AccountTariffPresentation.Overview(tariffs.Subscriptions.Count, tariffs.PendingActivation.Count),
                TextWrapping = TextWrapping.Wrap
            });
            accountSummary.Children.Add(new TextBlock { Text = $"Трафик: {FormatTraffic(summary.TrafficUsedBytes)} / {FormatTraffic(summary.TrafficQuotaBytes)}" });

            accountSubscriptions.Children.Clear();
            if (tariffs.Subscriptions.Count == 0)
                accountSubscriptions.Children.Add(new TextBlock { Text = "Активных подписок пока нет." });
            foreach (var subscription in tariffs.Subscriptions)
            {
                var cardBody = new StackPanel { Spacing = 5 };
                var card = new Border { Padding = new Thickness(10), BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(8), Child = cardBody };
                cardBody.Children.Add(new TextBlock
                {
                    Text = subscription.PlanName + " · " + AccountTariffPresentation.SubscriptionStatus(subscription.Status),
                    FontWeight = Microsoft.UI.Text.FontWeights.SemiBold
                });
                cardBody.Children.Add(new TextBlock { Text = $"Начало: {subscription.StartsAt.ToLocalTime():g}" });
                cardBody.Children.Add(new TextBlock { Text = $"Окончание: {subscription.EndsAt?.ToLocalTime().ToString("g") ?? "не указано"} · Цена: {subscription.PriceKopecks / 100m:N2} ₽ / месяц" });
                var renew = new ToggleSwitch
                {
                    Header = "Автопродление",
                    IsOn = subscription.AutoRenew,
                    IsEnabled = AccountTariffPresentation.CanChangeAutoRenew(subscription.Status)
                };
                if (!renew.IsEnabled)
                    cardBody.Children.Add(new TextBlock { Text = "Автопродление недоступно для этого состояния подписки.", Opacity = .7 });
                renew.Toggled += async (_, _) => await RunAsync(async () =>
                {
                    if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
                    using var client = CreateAccountApi();
                    await client.SetSubscriptionAutoRenewAsync(refreshToken, subscription.Id, renew.IsOn);
                    if (AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken))
                        await RefreshAccountCabinetAsync();
                }, "Изменить автопродление");
                cardBody.Children.Add(renew);
                accountSubscriptions.Children.Add(card);
            }

            accountPending.Children.Clear();
            if (tariffs.PendingActivation.Count == 0)
                accountPending.Children.Add(new TextBlock { Text = "Предоплаченных тарифов нет." });
            for (int index = 0; index < tariffs.PendingActivation.Count; index++)
            {
                var purchase = tariffs.PendingActivation[index];
                var cardBody = new StackPanel { Spacing = 5 };
                var card = new Border { Padding = new Thickness(10), BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(8), Child = cardBody };
                cardBody.Children.Add(new TextBlock
                {
                    Text = $"{index + 1}. {purchase.PlanName} · {AccountTariffPresentation.PurchaseStatus(purchase.Status)}",
                    FontWeight = Microsoft.UI.Text.FontWeights.SemiBold
                });
                cardBody.Children.Add(new TextBlock { Text = $"Куплен: {purchase.PurchasedAt.ToLocalTime():g} · Сумма: {purchase.PriceKopecks / 100m:N2} ₽" });
                if (index == 0)
                {
                    cardBody.Children.Add(Button("Активировать следующий тариф", () => ActivateAccountPurchaseAsync(refreshToken, purchase),
                        "Активировать первый ожидающий тариф. Порядок активации проверяет сервер."));
                }
                else
                {
                    cardBody.Children.Add(new TextBlock { Text = "Сначала активируйте или отмените предыдущую покупку в очереди.", Opacity = .75 });
                }
                cardBody.Children.Add(Button("Отменить и вернуть деньги", () => CancelAccountPurchaseAsync(refreshToken, purchase),
                    "Отменить ожидающий тариф и вернуть списанную сумму на баланс."));
                accountPending.Children.Add(card);
            }

            accountHistory.Children.Clear();
            if (tariffs.PurchaseHistory.Count == 0)
                accountHistory.Children.Add(new TextBlock { Text = "Покупок тарифов пока нет." });
            foreach (var purchase in tariffs.PurchaseHistory)
            {
                var details = purchase.ActivatedAt is { } activated
                    ? $" · Активирован: {activated.ToLocalTime():g}"
                    : "";
                accountHistory.Children.Add(new TextBlock
                {
                    Text = $"{purchase.PurchasedAt.ToLocalTime():g} · {purchase.PlanName} · {purchase.PriceKopecks / 100m:N2} ₽ · {AccountTariffPresentation.PurchaseStatus(purchase.Status)}{details}",
                    TextWrapping = TextWrapping.Wrap
                });
            }

            accountBillingHistory.Children.Clear();
            try
            {
                var billingItems = await api.GetBillingHistoryAsync(refreshToken);
                if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
                if (billingItems.Count == 0)
                    accountBillingHistory.Children.Add(new TextBlock { Text = "Операций пополнения и списания пока нет." });
                foreach (var item in billingItems)
                {
                    decimal amount = item.AmountKopecks / 100m;
                    string amountText = (amount > 0 ? "+" : "") + amount.ToString("N2") + " " + (item.Currency == "RUB" ? "₽" : item.Currency);
                    string details = string.IsNullOrWhiteSpace(item.Description) ? "" : " · " + item.Description;
                    if (!string.IsNullOrWhiteSpace(item.Provider)) details += " · " + item.Provider;
                    accountBillingHistory.Children.Add(new TextBlock
                    {
                        Text = $"{item.CreatedAt.ToLocalTime():g} · {AccountTariffPresentation.BillingKind(item.Kind)} · {AccountTariffPresentation.BillingStatus(item.Status)} · {amountText}{details}",
                        TextWrapping = TextWrapping.Wrap
                    });
                }
            }
            catch (AccountApiException error) when (
                error.StatusCode == System.Net.HttpStatusCode.NotFound ||
                error.StatusCode == System.Net.HttpStatusCode.NotImplemented)
            {
                if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
                accountBillingHistory.Children.Add(new TextBlock
                {
                    Text = "Сервер пока не предоставляет объединённую историю платежей. Она появится после обновления Account API.",
                    TextWrapping = TextWrapping.Wrap,
                    Opacity = .75
                });
            }

            accountCatalog.Children.Clear();
            if (catalog.Count == 0)
                accountCatalog.Children.Add(new TextBlock { Text = "Публичные тарифы пока не опубликованы." });
            foreach (var plan in catalog)
            {
                var cardBody = new StackPanel { Spacing = 5 };
                var card = new Border { Padding = new Thickness(10), BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(8), Child = cardBody };
                cardBody.Children.Add(new TextBlock { Text = plan.Name, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
                cardBody.Children.Add(new TextBlock
                {
                    Text = plan.PriceOnRequest
                        ? "Цена по запросу"
                        : $"{plan.MonthlyPriceKopecks / 100m:N2} ₽ / {AccountTariffPresentation.BillingInterval(plan.BillingInterval)}"
                });
                cardBody.Children.Add(new TextBlock { Text = $"Устройства: {plan.IncludedDevices} включено · максимум {plan.MaxDevices}" });
                if (plan.ExtraDeviceMonthlyKopecks > 0)
                    cardBody.Children.Add(new TextBlock { Text = $"Дополнительное устройство: {plan.ExtraDeviceMonthlyKopecks / 100m:N2} ₽ / месяц" });
                if (plan.MaxMembers > 1)
                    cardBody.Children.Add(new TextBlock { Text = $"Участников аккаунта: до {plan.MaxMembers}" });
                if (!plan.PriceOnRequest && plan.MonthlyPriceKopecks > 0)
                {
                    cardBody.Children.Add(Button("Купить и активировать", () => PurchaseAccountPlanAsync(refreshToken, plan, true)));
                    cardBody.Children.Add(Button("Купить впрок", () => PurchaseAccountPlanAsync(refreshToken, plan, false)));
                }
                accountCatalog.Children.Add(card);
            }
                if (!AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken)) return;
                accountStatus.Text = "Данные личного кабинета обновлены. История тарифных покупок и финансовых операций показана отдельно.";
            }
            catch (Exception error)
            {
                if (AccountTariffPresentation.IsCurrentSession(refreshToken, accountToken))
                    accountStatus.Text = "Не удалось обновить кабинет: " + error.Message;
            }
        }
        finally
        {
            accountRefreshGate.Release();
        }
    }

    private async Task PurchaseAccountPlanAsync(string sessionToken, AccountPlan plan, bool activateNow)
    {
        string intent = activateNow ? "Списать стоимость с баланса и активировать тариф сразу?" : "Списать стоимость с баланса и добавить тариф в очередь?";
        if (!await ConfirmAsync("Покупка тарифа", $"{plan.Name}. Стоимость: {plan.MonthlyPriceKopecks / 100m:N2} ₽. {intent}", "Подтвердить покупку")) return;
        if (!AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) return;

        string operationKey = plan.Id + (activateNow ? ":activate" : ":prepaid");
        if (!pendingTariffPurchaseKeys.TryGetValue(operationKey, out var idempotencyKey))
        {
            idempotencyKey = Guid.NewGuid().ToString("D");
            pendingTariffPurchaseKeys[operationKey] = idempotencyKey;
        }

        using var api = CreateAccountApi();
        await api.PurchaseTariffAsync(sessionToken, plan.Id, idempotencyKey, activateNow);
        if (!AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) return;
        pendingTariffPurchaseKeys.Remove(operationKey);
        await RefreshAccountCabinetAsync();
        if (AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken))
            ShowSuccess(activateNow ? "Покупка выполнена и тариф активирован." : "Покупка выполнена. Тариф добавлен в очередь.");
    }

    private async Task ActivateAccountPurchaseAsync(string sessionToken, TariffPurchase purchase)
    {
        if (!await ConfirmAsync("Активировать тариф?", $"Тариф «{purchase.PlanName}» будет активирован. Повторная оплата не требуется.", "Активировать")) return;
        if (!AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) return;
        using var api = CreateAccountApi();
        await api.ActivateTariffPurchaseAsync(sessionToken, purchase.Id);
        if (!AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) return;
        await RefreshAccountCabinetAsync();
        if (AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) ShowSuccess("Тариф активирован.");
    }

    private async Task CancelAccountPurchaseAsync(string sessionToken, TariffPurchase purchase)
    {
        if (!await ConfirmAsync(
                "Отменить покупку тарифа?",
                $"Тариф «{purchase.PlanName}». На баланс будет возвращено {purchase.PriceKopecks / 100m:N2} ₽. " +
                "Отменить можно только тариф, который ещё не активирован.",
                "Отменить и вернуть деньги"))
            return;
        if (!AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) return;

        try
        {
            using var api = CreateAccountApi();
            var cancelled = await api.CancelPendingTariffPurchaseAsync(sessionToken, purchase.Id);
            if (!AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) return;
            await RefreshAccountCabinetAsync();
            if (AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken))
                ShowSuccess($"Покупка отменена. Возвращено {cancelled.PriceKopecks / 100m:N2} ₽ на баланс.");
        }
        catch (AccountApiException error) when (error.StatusCode == System.Net.HttpStatusCode.Conflict)
        {
            if (!AccountTariffPresentation.IsCurrentSession(sessionToken, accountToken)) return;
            accountStatus.Text = "Этот тариф уже активирован или его статус изменился. Обновите данные кабинета.";
            await RefreshAccountCabinetAsync();
        }
    }

    private static string FormatTraffic(long? bytes) => bytes is null ? "—" : bytes.Value >= 1_000_000_000
        ? $"{bytes.Value / 1_000_000_000d:N2} GB" : $"{bytes.Value / 1_000_000d:N2} MB";
}
