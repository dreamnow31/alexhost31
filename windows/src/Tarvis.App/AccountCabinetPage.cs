using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace Tarvis.App;

internal sealed partial class MainWindow
{
    private readonly AccountSessionStore accountSession = new();
    private readonly StackPanel accountContent = new() { Spacing = 12 };
    private readonly TextBox accountUsername = new() { Header = "Логин", PlaceholderText = "Логин личного кабинета", MaxWidth = 420 };
    private readonly PasswordBox accountPassword = new() { Header = "Пароль", MaxWidth = 420 };
    private readonly TextBlock accountStatus = new() { TextWrapping = TextWrapping.Wrap };
    private readonly StackPanel accountSubscriptions = new() { Spacing = 8 };
    private readonly StackPanel accountPending = new() { Spacing = 8 };
    private readonly StackPanel accountCatalog = new() { Spacing = 8 };
    private readonly StackPanel accountHistory = new() { Spacing = 6 };
    private readonly StackPanel accountSummary = new() { Spacing = 6 };
    private string? accountToken;
    private long accountRequestGeneration;

    private void BuildAccountCabinetPage()
    {
        accountRequestGeneration++;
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
            accountContent.Children.Add(new TextBlock { Text = "Ожидают активации", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountPending);
            accountContent.Children.Add(new TextBlock { Text = "Каталог тарифов", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountCatalog);
            accountContent.Children.Add(new TextBlock { Text = "История покупок", FontSize = 18, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountContent.Children.Add(accountHistory);
            _ = RefreshAccountCabinetAsync();
        }
        accountContent.Children.Add(accountStatus);
        if (accountContent.Parent is null) body.Children.Add(accountContent);
    }

    private AccountApiClient CreateAccountApi() => new();

    private async Task AccountLoginAsync()
    {
        using var api = CreateAccountApi();
        string token = await api.LoginAsync(accountUsername.Text, accountPassword.Password);
        accountSession.WriteAccessToken(token);
        accountToken = token;
        accountPassword.Password = "";
        BuildAccountCabinetPage();
        ShowSuccess("Вход выполнен. Сессия защищена средствами Windows.");
    }

    private async Task AccountLogoutAsync()
    {
        accountRequestGeneration++;
        string? token = accountToken;
        if (!string.IsNullOrWhiteSpace(token))
        {
            using var api = CreateAccountApi();
            try { await api.LogoutAsync(token); }
            finally { accountSession.Clear(); accountToken = null; }
        }
        else { accountSession.Clear(); accountToken = null; }
        BuildAccountCabinetPage();
        ShowSuccess("Вы вышли из личного кабинета.");
    }

    private async Task RefreshAccountCabinetAsync()
    {
        string? token = accountToken;
        if (string.IsNullOrWhiteSpace(token)) return;
        long generation = ++accountRequestGeneration;
        bool IsCurrentRequest() => generation == accountRequestGeneration && token == accountToken;
        accountStatus.Text = "Загружаем данные личного кабинета…";
        try
        {
            using var api = CreateAccountApi();
            var summary = await api.GetSummaryAsync(token);
            if (!IsCurrentRequest()) return;
            var tariffs = await api.GetTariffsAsync(token);
            if (!IsCurrentRequest()) return;
            var catalog = await api.GetCatalogAsync();
            if (!IsCurrentRequest()) return;
            accountSummary.Children.Clear();
            accountSummary.Children.Add(new TextBlock { Text = $"Баланс: {(summary.BalanceRub is { } balance ? balance.ToString("N2") + " ₽" : "—")}", FontSize = 20, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            accountSummary.Children.Add(new TextBlock { Text = $"Тариф: {summary.PlanName ?? "—"} · Устройств: {summary.DeviceCount?.ToString() ?? "—"}" });
            accountSummary.Children.Add(new TextBlock { Text = $"Трафик: {FormatTraffic(summary.TrafficUsedBytes)} / {FormatTraffic(summary.TrafficQuotaBytes)}" });
            accountSubscriptions.Children.Clear();
            if (tariffs.Subscriptions.Count == 0) accountSubscriptions.Children.Add(new TextBlock { Text = "Активных подписок пока нет." });
            foreach (var subscription in tariffs.Subscriptions)
            {
                var cardBody = new StackPanel { Spacing = 5 };
                var card = new Border { Padding = new Thickness(10), BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(8), Child = cardBody };
                cardBody.Children.Add(new TextBlock { Text = subscription.PlanName + " · " + subscription.Status, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
                cardBody.Children.Add(new TextBlock { Text = $"До: {subscription.EndsAt?.ToLocalTime().ToString("g") ?? "без указанной даты"} · Цена: {subscription.PriceKopecks / 100m:N2} ₽" });
                var renew = new ToggleSwitch { Header = "Автопродление", IsOn = subscription.AutoRenew };
                renew.Toggled += async (_, _) => await RunAsync(async () =>
                {
                    using var client = CreateAccountApi();
                    await client.SetSubscriptionAutoRenewAsync(accountToken!, subscription.Id, renew.IsOn);
                    await RefreshAccountCabinetAsync();
                }, "Изменить автопродление");
                cardBody.Children.Add(renew);
                accountSubscriptions.Children.Add(card);
            }
            accountPending.Children.Clear();
            if (tariffs.PendingActivation.Count == 0) accountPending.Children.Add(new TextBlock { Text = "Предоплаченных тарифов нет." });
            foreach (var purchase in tariffs.PendingActivation)
            {
                accountPending.Children.Add(new TextBlock { Text = $"{purchase.PlanName} · {purchase.PriceKopecks / 100m:N2} ₽ · {purchase.PurchasedAt.ToLocalTime():g}" });
                accountPending.Children.Add(Button("Активировать", () => ActivateAccountPurchaseAsync(purchase), "Активировать следующий тариф в очереди."));
                accountPending.Children.Add(Button("Отменить и вернуть деньги", () => CancelAccountPurchaseAsync(purchase),
                    "Отменить ожидающий тариф и вернуть списанную сумму на баланс."));
            }
            accountHistory.Children.Clear();
            if (tariffs.PurchaseHistory.Count == 0) accountHistory.Children.Add(new TextBlock { Text = "Покупок пока нет." });
            foreach (var purchase in tariffs.PurchaseHistory)
                accountHistory.Children.Add(new TextBlock { Text = $"{purchase.PurchasedAt.ToLocalTime():g} · {purchase.PlanName} · {purchase.PriceKopecks / 100m:N2} ₽ · {purchase.Status}" });
            accountCatalog.Children.Clear();
            if (catalog.Count == 0) accountCatalog.Children.Add(new TextBlock { Text = "Публичные тарифы пока не опубликованы." });
            foreach (var plan in catalog)
            {
                var cardBody = new StackPanel { Spacing = 5 };
                var card = new Border { Padding = new Thickness(10), BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(8), Child = cardBody };
                cardBody.Children.Add(new TextBlock { Text = plan.Name, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
                cardBody.Children.Add(new TextBlock { Text = plan.PriceOnRequest ? "Цена по запросу" : $"{plan.MonthlyPriceKopecks / 100m:N2} ₽ / месяц · {plan.IncludedDevices} устройств включено" });
                if (!plan.PriceOnRequest && plan.MonthlyPriceKopecks > 0)
                {
                    cardBody.Children.Add(Button("Купить и активировать", () => PurchaseAccountPlanAsync(plan, true)));
                    cardBody.Children.Add(Button("Купить впрок", () => PurchaseAccountPlanAsync(plan, false)));
                }
                accountCatalog.Children.Add(card);
            }
            accountStatus.Text = "Данные обновлены.";
        }
        catch (AccountApiException error) when (error.StatusCode == System.Net.HttpStatusCode.Unauthorized)
        {
            if (!IsCurrentRequest()) return;
            accountRequestGeneration++;
            accountSession.Clear();
            accountToken = null;
            BuildAccountCabinetPage();
            accountStatus.Text = "Сессия истекла. Войдите снова, чтобы загрузить данные кабинета.";
        }
        catch (Exception error) { if (IsCurrentRequest()) accountStatus.Text = "Не удалось обновить кабинет: " + error.Message; }
    }

    private async Task PurchaseAccountPlanAsync(AccountPlan plan, bool activateNow)
    {
        string intent = activateNow ? "Списать стоимость с баланса и активировать тариф сразу?" : "Списать стоимость с баланса и добавить тариф в очередь?";
        if (!await ConfirmAsync("Покупка тарифа", $"{plan.Name}. Стоимость: {plan.MonthlyPriceKopecks / 100m:N2} ₽. {intent}", "Подтвердить покупку")) return;
        using var api = CreateAccountApi();
        await api.PurchaseTariffAsync(accountToken!, plan.Id, Guid.NewGuid().ToString("D"), activateNow);
        await RefreshAccountCabinetAsync();
        ShowSuccess(activateNow ? "Покупка выполнена и тариф активирован." : "Покупка выполнена. Тариф добавлен в очередь.");
    }

    private async Task ActivateAccountPurchaseAsync(TariffPurchase purchase)
    {
        if (!await ConfirmAsync("Активировать тариф?", $"Тариф «{purchase.PlanName}» будет активирован. Повторная оплата не требуется.", "Активировать")) return;
        using var api = CreateAccountApi();
        await api.ActivateTariffPurchaseAsync(accountToken!, purchase.Id);
        await RefreshAccountCabinetAsync();
        ShowSuccess("Тариф активирован.");
    }

    private async Task CancelAccountPurchaseAsync(TariffPurchase purchase)
    {
        if (!await ConfirmAsync(
                "Отменить покупку тарифа?",
                $"Тариф «{purchase.PlanName}». На баланс будет возвращено {purchase.PriceKopecks / 100m:N2} ₽. " +
                "Отменить можно только тариф, который ещё не активирован.",
                "Отменить и вернуть деньги"))
            return;

        try
        {
            using var api = CreateAccountApi();
            var cancelled = await api.CancelPendingTariffPurchaseAsync(accountToken!, purchase.Id);
            await RefreshAccountCabinetAsync();
            ShowSuccess($"Покупка отменена. Возвращено {cancelled.PriceKopecks / 100m:N2} ₽ на баланс.");
        }
        catch (AccountApiException error) when (error.StatusCode == System.Net.HttpStatusCode.Conflict)
        {
            accountStatus.Text = "Этот тариф уже активирован или его статус изменился. Обновите данные кабинета.";
            await RefreshAccountCabinetAsync();
        }
    }

    private static string FormatTraffic(long? bytes) => bytes is null ? "—" : bytes.Value >= 1_000_000_000
        ? $"{bytes.Value / 1_000_000_000d:N2} GB" : $"{bytes.Value / 1_000_000d:N2} MB";
}
