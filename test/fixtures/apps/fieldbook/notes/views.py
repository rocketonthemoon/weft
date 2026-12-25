from django.contrib.auth.decorators import login_required
from django.http import Http404
from django.shortcuts import render

NOTES = {24: "Most people plan on a phone.", 25: "Two of six gave up at the seat map."}


@login_required
def index(request):
    return render(request, "notes/index.html", {"notes": NOTES.items()})


@login_required
def detail(request, number):
    if number not in NOTES:
        raise Http404
    return render(request, "notes/detail.html", {"number": number, "text": NOTES[number]})
