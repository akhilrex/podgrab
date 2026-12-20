package service

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"

	"github.com/TheHippo/podcastindex"
	"github.com/kmagameguy/podgrab/model"
)

type SearchService interface {
	Query(q string) []*model.CommonSearchResultModel
}

type ItunesService struct {
}

const ITUNES_BASE = "https://itunes.apple.com"

func (service ItunesService) Query(q string) []*model.CommonSearchResultModel {
	url := fmt.Sprintf("%s/search?term=%s&entity=podcast", ITUNES_BASE, url.QueryEscape(q))

	body, _ := makeQuery(url)
	var response model.ItunesResponse
	json.Unmarshal(body, &response)

	var toReturn []*model.CommonSearchResultModel

	for _, obj := range response.Results {
		toReturn = append(toReturn, GetSearchFromItunes(obj))
	}

	return toReturn
}

type PodcastIndexService struct {
}

func podcastIndexCredentials() (key, secret string, ok bool) {
	key, secret = os.Getenv("PODCASTINDEX_KEY"), os.Getenv("PODCASTINDEX_SECRET")
	return key, secret, key != "" && secret != ""
}

func PodcastIndexConfigured() bool {
	_, _, ok := podcastIndexCredentials()
	return ok
}

func (service PodcastIndexService) Query(q string) []*model.CommonSearchResultModel {
  var toReturn []*model.CommonSearchResultModel
	key, secret, ok := podcastIndexCredentials()
	if !ok {
		log.Print("PodcastIndex search is disabled: set PODCASTINDEX_KEY and PODCASTINDEX_SECRET")
		return toReturn
	}

	c := podcastindex.NewClient(key, secret)
	podcasts, err := c.Search(q)
	if err != nil {
		log.Printf("PodcastIndex search failed: %v", err)
		return toReturn
	}

	for _, obj := range podcasts {
		toReturn = append(toReturn, GetSearchFromPodcastIndex(obj))
	}

	return toReturn
}
