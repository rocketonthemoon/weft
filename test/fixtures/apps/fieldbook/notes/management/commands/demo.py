from django.contrib.auth.models import User
from django.core.management.base import BaseCommand


class Command(BaseCommand):
    help = "Create the demo user"

    def handle(self, *args, **options):
        if not User.objects.filter(username="mira").exists():
            User.objects.create_user("mira", password="field-notes")
        self.stdout.write("mira can sign in")
