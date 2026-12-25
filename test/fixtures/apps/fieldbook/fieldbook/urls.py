from django.contrib.auth import views as auth
from django.urls import path

from notes import views

urlpatterns = [
    path("", views.index, name="index"),
    path("notes/<int:number>/", views.detail, name="detail"),
    path("login/", auth.LoginView.as_view(template_name="notes/login.html"), name="login"),
    path("logout/", auth.LogoutView.as_view(), name="logout"),
]
