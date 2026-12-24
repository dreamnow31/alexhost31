using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Tarvis.Core;

namespace Tarvis.App;

internal sealed partial class MainWindow
{
    private async Task RefreshAccountSpeedSummaryAsync()
    {
        if (closing || accountBusy || accountRefreshInFlight) return;
        accountRefreshInFlight = true;
        try
        {
            var session = accountApi.CurrentSession();
            accountUsername = session?.Username ?? "";
            if (session == null)
            {
                accountSummary = null;
                accountSpeedDetail.Text = "Войдите в личный кабинет, чтобы увидеть лимит VPN1 из тарифа или настройки администратора.";
            }
            else
            {
                accountSummary = await accountApi.RefreshAsync();
                accountSpeedDetail.Text = accountSummary?.MaxClientMbps == null
                    ? $"Аккаунт: {accountUsername}. Лимит скорости не задан."
                    : $"Аккаунт: {accountUsername}. Настроенное значение аккаунта; применение зависит от синхронизации с VPN-локацией.";
            }
        }
        catch (AccountApiException error)
        {
            accountUsername = accountApi.CurrentSession()?.Username ?? "";
            accountSpeedDetail.Text = error.Message;
            accountSummary = null;
        }
        catch (Exception)
        {
            accountSummary = null;
            accountSpeedDetail.Text = "Не удалось обновить данные личного кабинета. Проверьте подключение и адрес Account API.";
        }
        finally
        {
            accountRefreshInFlight = false;
            RefreshAccountSpeedPresentation();
        }
    }

    private void RefreshAccountSpeedPresentation()
    {
        if (accountUsername.Length == 0)
        {
            accountSpeedValue.Text = "Войдите в личный кабинет";
        }
        else if (accountSummary == null)
        {
            accountSpeedValue.Text = "Данные лимита недоступны";
        }
        else
        {
            accountSpeedValue.Text = AccountApiClient.FormatSpeedLimit(accountSummary.MaxClientMbps);
        }
        if (accountLoginButton != null)
        {
            accountLoginButton.Content = accountUsername.Length == 0 ? "Войти в личный кабинет" : "Сменить аккаунт";
            accountLoginButton.IsEnabled = !accountBusy;
        }
        if (accountLogoutButton != null)
        {
            accountLogoutButton.Visibility = accountUsername.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
            accountLogoutButton.IsEnabled = !accountBusy;
        }
    }

    private async Task AccountLoginAsync()
    {
        if (accountBusy || closing) return;
        var username = new TextBox { Header = "Логин", MaxLength = 64, PlaceholderText = "Имя аккаунта" };
        var password = new PasswordBox { Header = "Пароль", MaxLength = 72, PlaceholderText = "Пароль личного кабинета" };
        var content = new StackPanel { Spacing = 10 };
        content.Children.Add(username);
        content.Children.Add(password);
        var dialog = new ContentDialog
        {
            Title = "Вход в личный кабинет",
            Content = content,
            PrimaryButtonText = "Войти",
            CloseButtonText = "Отмена",
            DefaultButton = ContentDialogButton.Primary,
            XamlRoot = body.XamlRoot,
        };
        ContentDialogResult result;
        try { result = await dialog.ShowAsync(); }
        catch (Exception) { accountSpeedDetail.Text = "Не удалось открыть окно входа."; return; }
        if (result != ContentDialogResult.Primary) return;

        accountBusy = true;
        accountSpeedValue.Text = "Проверяем аккаунт…";
        RefreshAccountSpeedPresentation();
        try
        {
            accountSummary = await accountApi.LoginAsync(username.Text, password.Password);
            accountUsername = username.Text.Trim();
            accountSpeedDetail.Text = accountSummary.MaxClientMbps == null
                ? $"Аккаунт: {accountUsername}. Лимит скорости не задан."
                : $"Аккаунт: {accountUsername}. Настроенное значение аккаунта; применение зависит от синхронизации с VPN-локацией.";
        }
        catch (AccountApiException error)
        {
            accountSpeedDetail.Text = error.Message;
        }
        catch (Exception)
        {
            accountSpeedDetail.Text = "Не удалось войти в личный кабинет. Проверьте адрес API и подключение.";
        }
        finally
        {
            password.Password = "";
            accountBusy = false;
            RefreshAccountSpeedPresentation();
        }
    }

    private async Task AccountLogoutAsync()
    {
        if (accountBusy || closing) return;
        accountBusy = true;
        RefreshAccountSpeedPresentation();
        try
        {
            await accountApi.LogoutAsync();
            accountUsername = "";
            accountSummary = null;
            accountSpeedDetail.Text = "Сессия личного кабинета завершена.";
        }
        catch (Exception)
        {
            accountSpeedDetail.Text = "Локальная сессия удалена. Сервер не подтвердил завершение сессии.";
            accountUsername = "";
            accountSummary = null;
        }
        finally
        {
            accountBusy = false;
            RefreshAccountSpeedPresentation();
        }
    }
}
