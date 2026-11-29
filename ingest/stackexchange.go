package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"seek/corpus"
)

const (
	seAPI             = "https://api.stackexchange.com/2.3"
	seAnswersPerQ     = 5
	seMinAnswerScore  = 1
	seMinAnswerLength = 200
)

// StackExchangeSites are the network sites seek will search. Their content
// is published under Creative Commons licences that allow quoting with
// attribution, and each post states its licence.
var StackExchangeSites = map[string]string{
	"stackoverflow":       "Stack Overflow",
	"softwareengineering": "Software Engineering Stack Exchange",
	"serverfault":         "Server Fault",
	"superuser":           "Super User",
	"dba":                 "Database Administrators Stack Exchange",
	"datascience":         "Data Science Stack Exchange",
	"stats":               "Cross Validated",
	"ai":                  "Artificial Intelligence Stack Exchange",
	"cs":                  "Computer Science Stack Exchange",
	"cstheory":            "Theoretical Computer Science Stack Exchange",
	"security":            "Information Security Stack Exchange",
	"devops":              "DevOps Stack Exchange",
	"unix":                "Unix & Linux Stack Exchange",
	"networkengineering":  "Network Engineering Stack Exchange",
	"robotics":            "Robotics Stack Exchange",
	"electronics":         "Electrical Engineering Stack Exchange",
	"math":                "Mathematics Stack Exchange",
	"physics":             "Physics Stack Exchange",
	"academia":            "Academia Stack Exchange",
	"ux":                  "User Experience Stack Exchange",
	"workplace":           "The Workplace Stack Exchange",
	"pm":                  "Project Management Stack Exchange",
	"economics":           "Economics Stack Exchange",
	"quant":               "Quantitative Finance Stack Exchange",
	"crypto":              "Cryptography Stack Exchange",
	"sqa":                 "Software Quality Assurance & Testing Stack Exchange",
	"gamedev":             "Game Development Stack Exchange",
	"opensource":          "Open Source Stack Exchange",
	"softwarerecs":        "Software Recommendations Stack Exchange",
	"webmasters":          "Webmasters Stack Exchange",
	"askubuntu":           "Ask Ubuntu",
	"apple":               "Ask Different",
	"android":             "Android Enthusiasts Stack Exchange",
	"raspberrypi":         "Raspberry Pi Stack Exchange",
	"arduino":             "Arduino Stack Exchange",
	"tex":                 "TeX - LaTeX Stack Exchange",
	"biology":             "Biology Stack Exchange",
	"chemistry":           "Chemistry Stack Exchange",
	"astronomy":           "Astronomy Stack Exchange",
	"space":               "Space Exploration Stack Exchange",
	"aviation":            "Aviation Stack Exchange",
	"medicalsciences":     "Medical Sciences Stack Exchange",
	"psychology":          "Psychology & Neuroscience Stack Exchange",
	"philosophy":          "Philosophy Stack Exchange",
	"history":             "History Stack Exchange",
	"law":                 "Law Stack Exchange",
	"money":               "Personal Finance & Money Stack Exchange",
	"english":             "English Language & Usage Stack Exchange",
	"cooking":             "Seasoned Advice",
	"diy":                 "Home Improvement Stack Exchange",
	"gardening":           "Gardening & Landscaping Stack Exchange",
	"fitness":             "Physical Fitness Stack Exchange",
	"travel":              "Travel Stack Exchange",
	"photo":               "Photography Stack Exchange",
	"mechanics":           "Motor Vehicle Maintenance & Repair Stack Exchange",
	"bicycles":            "Bicycles Stack Exchange",
}

type seOwner struct {
	DisplayName string `json:"display_name"`
}

type seQuestion struct {
	QuestionID     int64   `json:"question_id"`
	Title          string  `json:"title"`
	Link           string  `json:"link"`
	Body           string  `json:"body"`
	Owner          seOwner `json:"owner"`
	CreationDate   int64   `json:"creation_date"`
	ContentLicense string  `json:"content_license"`
	AnswerCount    int     `json:"answer_count"`
}

type seAnswer struct {
	AnswerID   int64   `json:"answer_id"`
	QuestionID int64   `json:"question_id"`
	Body       string  `json:"body"`
	Owner      seOwner `json:"owner"`
	Score      int     `json:"score"`
	IsAccepted bool    `json:"is_accepted"`
}

// SearchStackExchange finds answered questions on one site and returns each
// as a thread document: the question followed by its best answers. It uses
// the public API, so no page is scraped.
func (f *Fetcher) SearchStackExchange(ctx context.Context, site, query string, limit int) ([]corpus.NewDocument, error) {
	siteName, ok := StackExchangeSites[site]
	if !ok {
		return nil, fmt.Errorf("unknown Stack Exchange site %q", site)
	}

	params := url.Values{}
	params.Set("order", "desc")
	params.Set("sort", "relevance")
	params.Set("q", query)
	params.Set("site", site)
	params.Set("answers", "1")
	params.Set("pagesize", strconv.Itoa(limit))
	params.Set("filter", "withbody")
	body, err := f.GetJSON(ctx, seAPI+"/search/advanced?"+params.Encode())
	if err != nil {
		return nil, err
	}
	var found struct {
		Items []seQuestion `json:"items"`
	}
	if err := json.Unmarshal(body, &found); err != nil {
		return nil, fmt.Errorf("decode Stack Exchange search: %w", err)
	}
	if len(found.Items) == 0 {
		return nil, nil
	}

	ids := make([]string, len(found.Items))
	for idx, question := range found.Items {
		ids[idx] = strconv.FormatInt(question.QuestionID, 10)
	}
	params = url.Values{}
	params.Set("order", "desc")
	params.Set("sort", "votes")
	params.Set("site", site)
	params.Set("pagesize", strconv.Itoa(len(ids)*8))
	params.Set("filter", "withbody")
	body, err = f.GetJSON(ctx, seAPI+"/questions/"+strings.Join(ids, ";")+"/answers?"+params.Encode())
	if err != nil {
		return nil, err
	}
	var answered struct {
		Items []seAnswer `json:"items"`
	}
	if err := json.Unmarshal(body, &answered); err != nil {
		return nil, fmt.Errorf("decode Stack Exchange answers: %w", err)
	}
	answers := map[int64][]seAnswer{}
	for _, answer := range answered.Items {
		answers[answer.QuestionID] = append(answers[answer.QuestionID], answer)
	}

	var docs []corpus.NewDocument
	for _, question := range found.Items {
		if doc, ok := threadFromStackExchange(question, answers[question.QuestionID], siteName); ok {
			docs = append(docs, doc)
		}
	}
	return docs, nil
}

func threadFromStackExchange(question seQuestion, answers []seAnswer, siteName string) (corpus.NewDocument, bool) {
	link, err := NormalizeURL(question.Link)
	if err != nil {
		return corpus.NewDocument{}, false
	}
	base, err := url.Parse(link)
	if err != nil {
		return corpus.NewDocument{}, false
	}
	doc := corpus.NewDocument{
		URL:     link,
		Kind:    corpus.DocThread,
		Title:   collapseSpace(html.UnescapeString(question.Title)),
		Author:  collapseSpace(html.UnescapeString(question.Owner.DisplayName)),
		Site:    siteName,
		License: question.ContentLicense,
	}
	if question.CreationDate > 0 {
		doc.PublishedAt = time.Unix(question.CreationDate, 0).UTC()
	}

	// The question comes first so every answer can point back at it.
	for _, block := range postBlocks(question.Body, corpus.KindQuestion) {
		block.Group = int(question.QuestionID)
		block.Author = doc.Author
		block.Permalink = link
		doc.Passages = append(doc.Passages, block)
	}
	if len(doc.Passages) == 0 {
		doc.Passages = append(doc.Passages, corpus.NewPassage{
			Kind: corpus.KindQuestion, Group: int(question.QuestionID), Author: doc.Author,
			Permalink: link, Text: doc.Title, ParentOrdinal: -1,
		})
	}

	kept := 0
	for _, answer := range answers {
		if kept >= seAnswersPerQ {
			break
		}
		if (answer.Score < seMinAnswerScore && !answer.IsAccepted) || len(answer.Body) < seMinAnswerLength {
			continue
		}
		author := collapseSpace(html.UnescapeString(answer.Owner.DisplayName))
		permalink := base.Scheme + "://" + base.Host + "/a/" + strconv.FormatInt(answer.AnswerID, 10)
		added := false
		for _, block := range postBlocks(answer.Body, corpus.KindAnswer) {
			block.Group = int(answer.AnswerID)
			block.Author = author
			block.Permalink = permalink
			block.ParentOrdinal = 0
			doc.Passages = append(doc.Passages, block)
			added = true
		}
		if added {
			kept++
		}
	}
	return doc, kept > 0
}
